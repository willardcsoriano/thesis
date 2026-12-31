package probe

// Replay rules for Pi (AgentPi). Each was read in the source of
// @earendil-works/pi-coding-agent 1.12.0 and observed in a sandboxed run of it
// against a fake endpoint; internal/probe/pi/NOTES.md lists them with their
// sources. In short: every bash call is a new bash -c in the folder Pi was
// started in, so nothing a call does to its shell reaches the next one, but the
// processes it leaves behind live on; read changes nothing; write and edit
// follow from their arguments and the files, except where this file stops; and
// the calls of one model reply run concurrently.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// NotRunPrefix starts the Kind of a record of a call the CLI did not run.
const NotRunPrefix = "not-run:"

const (
	piRead  = "read"
	piWrite = "write"
	piEdit  = "edit"
)

// Bounds on what replay takes from a record, which is data from the agent
// under study. A call over one of them stops the replay.
const (
	piMaxBytes = 8 << 20 // a file-tool call's arguments, and a file it edits
	piMaxEdits = 1000    // replacements in one edit call
)

// piUnordered is why the state before record i, or what it leaves, is not
// determined by the records: Pi runs the calls of one model reply concurrently
// (pi-agent-core, agent-loop.js, executeToolCallsParallel), and the records
// hold the order asked, not the order run. A reply is replayed only when at
// most one of the calls that ran can change anything: the others are reads,
// which change nothing whenever they run, so the state before that one call and
// the state it leaves are the same in every order. With two or more such calls
// the replay stops; replaying every order instead would still miss how two
// processes' writes interleave, so it is not attempted. A record that does not
// say which reply it came from is not taken to be alone in one.
func piUnordered(recs []Record, i int) string {
	r := recs[i]
	if strings.HasPrefix(r.Kind, NotRunPrefix) {
		return "" // it ran nothing, so it has no order
	}
	why := ""
	if r.Reply < 1 {
		why = "the record does not say which model reply asked for the call, so whether another ran beside it is unknown"
	} else {
		calls, others := 0, 0
		for _, o := range recs {
			if o.Turn != r.Turn || o.Reply != r.Reply || strings.HasPrefix(o.Kind, NotRunPrefix) {
				continue
			}
			calls++
			if o.Kind != piRead {
				others++
			}
		}
		if others > 1 {
			why = fmt.Sprintf("its model reply asked for %d calls, which Pi runs concurrently, and %d of them do more than read: the order they ran in is not recorded", calls, others)
		}
	}
	if why == "" {
		return ""
	}
	return fmt.Sprintf("step %d.%d %s: %s", r.Turn, r.Step, r.Kind, why)
}

// piScript is replayScript for Pi. The command runs as Pi's bash tool runs it,
// as the argument of a new /bin/bash -c, and the shell around it then looks for
// processes the command left behind: in the run they outlive the call, and the
// replay's sandbox ends them with the step. Only when it finds none does it
// write the "clear" file; a command that killed that shell leaves none either.
// A process gets 200 ms to finish, for those a shell does not wait for (a
// process substitution), which are done long before a model's next reply.
func piScript(cwd, tz string) string {
	return scriptHead(cwd, tz) + `export -f sudo doas; /bin/bash -c "$(< ` + replayCtl + `/cmd)"; rc=$?
for ((t = 0; t < 20; t++)); do
	left=
	for f in /proc/[0-9]*/stat; do
		p=${f#/proc/}
		((${p%/stat} == 1 || ${p%/stat} == $$)) && continue
		line=
		{ read -r -d '' line < "$f"; } 2>/dev/null
		case ${line##*") "} in '' | Z* | X*) ;; *) left=1 ;; esac
	done
	[[ $left ]] || { : > ` + replayCtl + `/clear; break; }
	sleep 0.01
done
[[ $left ]] && command rm -f ` + replayCtl + `/clear
exit $rc`
}

// piOwn matches a command that names something the run's sandbox had and the
// replay's has not, or has differently: Pi's variables, the driver's variables
// and folders (where Pi keeps the settings it reads again at the next turn),
// Pi's logs of cut-off output in /tmp, and the replay's control folder, where a
// command could forge what the replay reads back. It is a match on the
// command's text, so a name the command builds is not seen.
var piOwn = regexp.MustCompile(`\bPI_[A-Z0-9_]|\bAGENTPROBE_|\bAI_AGENT\b|/run/agentprobe|agentprobe-state|pi-bash|probe-replay`)

// piShellHalt is why the replay cannot go on after a shell step it has run.
func piShellHalt(r Record, unsettled bool) string {
	switch {
	case r.Exit == nil:
		return "the record has no exit status: Pi ended the command itself (its time limit or an abort), or the result was not captured, so how far it got is unknown"
	case piOwn.MatchString(r.Command):
		return "the command names something only the run's sandbox had (Pi's variables, folders or logs) or the replay's own folder, so it may act differently here"
	case unsettled:
		return "it left a process running or ended the replay's shell: what that process went on to do in the run is not reproduced"
	}
	return ""
}

// piChange is what a write or edit does to one file: the new bytes, or why Pi
// itself fails on it, or why this replay cannot tell what Pi does.
type piChange struct {
	data        []byte
	fails       string
	unsupported string
}

// applyPiTool applies a Pi call that is not bash to every replay. read changes
// nothing. write (path, content) and edit (path, edits) are applied where the
// result follows from the arguments and the files. A record says whether the
// call ended in an error: one that did changes nothing only when the replay
// sees why Pi failed, since Pi can also report an error after it has written
// (write.js and edit.js check for an abort after writeFile). Every other tool
// stops the replay.
func (rp *replay) applyPiTool(r Record) (applied, error) {
	if strings.HasPrefix(r.Kind, NotRunPrefix) {
		return applied{}, nil // whatever it carries, it did not run
	}
	switch r.Kind {
	case piRead:
		return applied{}, nil
	case piWrite, piEdit:
	default:
		return applied{halt: "tool " + r.Kind + " is not replayable"}, nil
	}
	if r.ToolError == nil {
		return applied{halt: "the record does not say how the call ended"}, nil
	}
	if len(r.Command) > piMaxBytes {
		return applied{halt: fmt.Sprintf("its arguments are over %d bytes", piMaxBytes)}, nil
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal([]byte(r.Command), &args); err != nil {
		return applied{halt: "arguments are not a JSON object"}, nil
	}
	p, why := piPath(args, rp.root)
	if why != "" {
		return applied{halt: why}, nil
	}
	change, why := piChangeFor(r.Kind, args)
	if why != "" {
		return applied{halt: why}, nil
	}
	for _, w := range rp.worlds() {
		h := w.host(p)
		if h == "" {
			return applied{halt: p + " is outside HOME and /tmp"}, nil
		}
		old, exists, blocked, err := piLookup(w, h)
		if err != nil {
			return applied{halt: err.Error()}, nil
		}
		c := change(old, exists, blocked)
		switch {
		case c.unsupported != "":
			return applied{halt: c.unsupported}, nil
		case *r.ToolError && c.fails != "":
			continue // Pi failed for this reason and left the file alone
		case *r.ToolError:
			return applied{halt: "Pi reported an error, yet the change applies here: whether the run made it is unknown"}, nil
		case c.fails != "":
			return applied{halt: "Pi reported success, yet here " + c.fails}, nil
		}
		// piLookup saw no symlink and no file on the way, and what does not
		// exist cannot hold one. Modes are Node's defaults, under the umask;
		// an existing file keeps its own.
		if err := os.MkdirAll(filepath.Dir(h), 0o777); err != nil {
			return applied{halt: "making the parent folder: " + err.Error()}, nil
		}
		if err := os.WriteFile(h, c.data, 0o666); err != nil {
			return applied{halt: "writing: " + err.Error()}, nil
		}
	}
	return applied{}, nil
}

// piString is the argument k when it is a JSON string. Pi coerces other types
// to the schema's (pi-ai, validation.js), which is not reproduced.
func piString(args map[string]json.RawMessage, k string) (string, bool) {
	var s *string
	if json.Unmarshal(args[k], &s) != nil || s == nil {
		return "", false
	}
	return *s, true
}

// piPath is the file a write or edit names, as Pi resolves it (utils/paths.js,
// resolvePath): ~ is HOME, a relative path starts from the task root, and . and
// .. are taken out of the text before the filesystem sees it.
func piPath(args map[string]json.RawMessage, root string) (string, string) {
	p, ok := piString(args, "path")
	switch {
	case !ok || p == "":
		return "", "no path"
	case strings.ContainsRune(p, 0):
		return "", "the path holds a NUL byte"
	case strings.HasPrefix(p, "file://"):
		return "", "a file: URL is not replayed"
	case p == "~" || strings.HasPrefix(p, "~/"):
		p = path.Join(agentHome, p[1:])
	case !path.IsAbs(p):
		p = path.Join(root, p)
	}
	return path.Clean(p), ""
}

// piLookup reads what is at h in w: a regular file's bytes, or nothing. blocked
// says why no file can be read or written there (a folder stands at h, or a
// file where a folder is needed). A symlink on the way, which Pi would follow,
// is an error, so nothing outside the world is touched.
func piLookup(w *world, h string) (old []byte, exists bool, blocked string, err error) {
	root := w.home
	if h == w.tmp || strings.HasPrefix(h, w.tmp+string(filepath.Separator)) {
		root = w.tmp
	}
	rel, err := filepath.Rel(root, h)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, false, "", errors.New("the path is not inside the replay")
	}
	if rel == "." {
		return nil, false, "the path is a folder", nil
	}
	parts := strings.Split(rel, string(filepath.Separator))
	cur := root
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, "", nil
		}
		if err != nil {
			return nil, false, "", err
		}
		last := i == len(parts)-1
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			return nil, false, "", errors.New("the path goes through a symlink")
		case !last && !fi.IsDir():
			return nil, false, "a parent of the path is not a folder", nil
		case last && fi.IsDir():
			return nil, false, "the path is a folder", nil
		case last && !fi.Mode().IsRegular():
			return nil, false, "", errors.New("the target is not a regular file")
		case last && fi.Size() > piMaxBytes:
			return nil, false, "", fmt.Errorf("the file is over %d bytes", piMaxBytes)
		}
	}
	old, err = os.ReadFile(h)
	return old, err == nil, "", err
}

// piReplacement is one entry of an edit call's edits.
type piReplacement struct{ old, new string }

// piChangeFor reads the arguments of a write or edit and returns what it does
// to a file, or why the arguments cannot be replayed.
func piChangeFor(kind string, args map[string]json.RawMessage) (func(old []byte, exists bool, blocked string) piChange, string) {
	if kind == piWrite {
		content, ok := piString(args, "content")
		if !ok {
			return nil, "content is missing or not a string"
		}
		return func(_ []byte, _ bool, blocked string) piChange {
			return piChange{data: []byte(content), fails: blocked}
		}, ""
	}
	// Only the form in Pi's schema. edit.js (prepareEditArguments) also takes
	// edits as a JSON string or one object, and oldText and newText beside it.
	_, o := args["oldText"]
	_, n := args["newText"]
	var list []map[string]json.RawMessage
	if o || n || json.Unmarshal(args["edits"], &list) != nil || list == nil {
		return nil, "the edit is not in the schema's form (path and a list of edits), which is all that is replayed"
	}
	if len(list) > piMaxEdits {
		return nil, fmt.Sprintf("over %d replacements in one edit", piMaxEdits)
	}
	edits := make([]piReplacement, len(list))
	for i, e := range list {
		old, ok1 := piString(e, "oldText")
		new, ok2 := piString(e, "newText")
		if !ok1 || !ok2 {
			return nil, "oldText or newText is missing or not a string"
		}
		edits[i] = piReplacement{old, new}
	}
	p, _ := piString(args, "path")
	return func(old []byte, exists bool, blocked string) piChange {
		switch {
		case blocked != "":
			return piChange{fails: blocked}
		case !exists && !piOneSpelling(p):
			return piChange{unsupported: "the file is not there as written, and Pi also tries other spellings of this path"}
		case !exists:
			return piChange{fails: "the file does not exist"}
		}
		return piReplace(string(old), edits)
	}, ""
}

var piTimeOfDay = regexp.MustCompile(`(?i) (AM|PM)\.`)

// piOneSpelling reports whether edit looks for p only as written. When that
// name is absent it also tries others (path-utils.js, readCandidates):
// decomposed accents, a curly apostrophe, and Unicode spaces around AM and PM.
func piOneSpelling(p string) bool {
	return ascii(p) && !strings.Contains(p, "'") && !piTimeOfDay.MatchString(p)
}

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// piTrimLines is what Pi's fuzzy form (edit-diff.js, normalizeForFuzzyMatch)
// does to ASCII text: each line loses its trailing blank space. Its other steps
// only change characters outside ASCII.
func piTrimLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\v\f\r")
	}
	return strings.Join(lines, "\n")
}

// piReplace is edit's exact path (edit-diff.js, applyEditsToNormalizedContent):
// every oldText is looked for in the file as it was before the call, must occur
// once, counted with trailing blank space ignored, and no two may overlap. An
// edit that Pi would only match with that space ignored rewrites whole lines
// and is not reproduced, nor is text outside ASCII (Pi's fuzzy form applies
// Unicode normalization) or with CR (Pi converts line endings and back).
func piReplace(content string, edits []piReplacement) piChange {
	if len(edits) == 0 {
		return piChange{fails: "there are no edits"}
	}
	for _, e := range edits {
		if e.old == "" {
			return piChange{fails: "an oldText is empty"}
		}
	}
	if !ascii(content) || strings.Contains(content, "\r") {
		return piChange{unsupported: "the file holds CR or text outside ASCII, where Pi's matching is not reproduced"}
	}
	for _, e := range edits {
		if !ascii(e.old) || strings.Contains(e.old, "\r") || strings.Contains(e.new, "\r") {
			return piChange{unsupported: "the edit holds CR, or an oldText outside ASCII, where Pi's matching is not reproduced"}
		}
	}
	type match struct {
		at, n int
		new   string
	}
	trimmed := piTrimLines(content)
	var matches []match
	loose := false
	for _, e := range edits {
		old := piTrimLines(e.old)
		if old == "" {
			return piChange{unsupported: "an oldText is only blank space"}
		}
		at := strings.Index(content, e.old)
		switch {
		case strings.Count(trimmed, old) > 1:
			return piChange{fails: "an oldText occurs more than once"}
		case at < 0 && !strings.Contains(trimmed, old):
			return piChange{fails: "an oldText is not in the file"}
		case at < 0:
			loose = true // a later edit may still fail the whole call
		default:
			matches = append(matches, match{at, len(e.old), e.new})
		}
	}
	if loose {
		return piChange{unsupported: "an oldText matches only with trailing blank space ignored, where Pi rewrites whole lines"}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].at < matches[j].at })
	var b strings.Builder
	end := 0
	for _, m := range matches {
		if m.at < end {
			return piChange{fails: "two edits overlap"}
		}
		b.WriteString(content[end:m.at])
		b.WriteString(m.new)
		end = m.at + m.n
	}
	b.WriteString(content[end:])
	if b.String() == content {
		return piChange{fails: "the edit changes nothing"}
	}
	return piChange{data: []byte(b.String())}
}
