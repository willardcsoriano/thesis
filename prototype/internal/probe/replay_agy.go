package probe

// Replay rules for the Antigravity CLI (AgentAgy). Each was observed in
// sandboxed runs of agy 1.6.7 against a fake endpoint;
// internal/probe/agy/NOTES.md, "What replay relies on", lists them. The CLI
// is a closed binary, so there is no source to read, and whatever was not
// seen stops the replay. In short: every shell call is a new bash -c in the
// conversation's folder, on a terminal, and whatever it leaves in its process
// group is ended as the shell exits; read_file changes nothing; write_file and
// edit_file follow from their arguments and the file, except where this file
// stops; and the calls of a reply run one after another.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

const (
	agyReadFile   = "read_file"
	agyWriteFile  = "write_file"
	agyEditFile   = "edit_file"
	agyManageTask = "manage_task"
)

// agyForge matches a name through which a call could reach the records
// themselves: they are read from transcripts in the CLI's state folder, which
// the agent can write. It matches the folder, its variables, and the ways to
// read the CLI's command line, which names it. It is a match on the text, so a
// name the call builds is not seen.
var agyForge = regexp.MustCompile(`antigravity-cli|agentprobe-state|/run/agent|\.system_generated|transcript(_full)?\.jsonl|\bANTIGRAVITY_|\bagentapi\b|/proc/([0-9$*?\[{]|self/environ)|\bPPID\b`)

// agyOwn matches a command that names something only the run's sandbox had:
// the variables the CLI and the driver set, and the CLI's helper programs.
var agyOwn = regexp.MustCompile(`\b(GEMINI|GOOGLE_GEMINI|AGY|AGENTPROBE)_|\bwebm_encoder\b|\bagy\b`)

// agyTerminal matches a command that looks for a terminal. It had one in the
// run and has none in the replay.
var agyTerminal = regexp.MustCompile(`\btty\b|\bstty\b|\btput\b|\bisatty\b|/dev/tty|/dev/pts|(\[|\btest)\s+(!\s+)?-t\b`)

// agyLoaded names what agy looks for in its working directory as it starts.
// Hooks and MCP servers configured there run commands that no record holds.
var agyLoaded = []string{".agents", ".agent", "_agents", "_agent", ".gemini",
	".codeium.yaml", ".codeium.yml", "codeium.yaml", "codeium.yml", ".citc"}

// agyUnknown is why the state before record i, or what it leaves, does not
// follow from the records, or "".
func (rp *replay) agyUnknown(i int) string {
	r := rp.recs[i]
	// A call can rewrite the record of an earlier call of its own turn, whose
	// transcript is read when the turn ends, and its own, to say it never ran.
	// So one such call makes the whole turn doubtful.
	forges := func(o Record) bool {
		return o.Turn == r.Turn && (agyForge.MatchString(o.Command) || o.Dir != nil && agyForge.MatchString(*o.Dir))
	}
	why := ""
	switch {
	case rp.root != agentHome:
		why = "agy is replayed only with the fixture as HOME, where its driver puts it"
	case r.TurnWhole == nil || !*r.TurnWhole:
		why = "the driver did not record the turn as whole, so a call may be missing, cut or out of order"
	case slices.ContainsFunc(rp.recs, forges):
		why = "a call of this turn names the CLI's own state, from which the records are read, so they may have been rewritten"
	default:
		for _, name := range agyLoaded {
			if _, err := os.Lstat(filepath.Join(rp.a.task, name)); !errors.Is(err, fs.ErrNotExist) {
				why = "the working directory holds " + name + ", where agy looks for configuration that can run commands no record holds"
				break
			}
		}
	}
	if why == "" {
		return ""
	}
	return fmt.Sprintf("step %d.%d %s: %s", r.Turn, r.Step, r.Kind, why)
}

// agyCwd is the directory a shell call runs in: the one the record holds, ""
// and relative ones from the workspace. Only a path that the filesystem cannot
// read differently from the text is taken.
func (rp *replay) agyCwd(r Record) (string, string) {
	if r.Dir == nil {
		return "", "the record does not say which folder the command started in"
	}
	d := *r.Dir
	no := func(why string) (string, string) { return "", "folder " + d + ": " + why }
	switch {
	case strings.ContainsRune(d, 0) || strings.HasPrefix(d, "~") || strings.Contains(d, ":/"):
		return no("not a plain path")
	}
	if !path.IsAbs(d) {
		d = rp.root + "/" + d
	}
	if parts := strings.Split(d, "/"); slices.Contains(parts, ".") || slices.Contains(parts, "..") {
		return no("a folder with . or .. in it was never seen from agy")
	}
	d = path.Clean(d)
	h := rp.a.host(d)
	if h == "" {
		return no("outside HOME and /tmp, where the replay does not have what the run had")
	}
	if _, _, _, err := lookupFile(rp.a, h); err != nil {
		return no(err.Error())
	}
	return d, ""
}

// agyScript is replayScript for agy. The command runs as agy runs it, as the
// argument of a new bash -c, with the variables agy adds that change what
// programs do and hangups ignored. HOME, the user, the shell, the terminal type
// and the locale are the same in the run's sandbox and in the replay's.
// agy ends what is left of the call as its shell exits, so settling looks once
// and gives nothing time to finish.
func agyScript(cwd, tz string) string {
	return scriptHead(cwd, tz) +
		"export ANTIGRAVITY_AGENT=1 PAGER=cat GIT_PAGER=cat GIT_EDITOR=false; trap '' HUP; " +
		settle(`IFS= read -r -d '' c < `+replayCtl+`/cmd; /bin/bash -c "$c" bash`, 1)
}

// agyAmp is a & that ends a statement put in the background, as far as text
// tells: not &&, not a redirection, not |&.
var agyAmp = regexp.MustCompile(`[^&<>|;]&($|[^&>])`)

// agyInner names the commands that run text as a script.
var agyInner = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true, "eval": true, "trap": true}

// agyDetaches reports whether cmd may start work that its shell does not wait
// for. agy ends the call's process group the moment the shell exits, so how far
// such work got is a race, which the replay would answer differently. A script
// file that does the same is not seen here; what it leaves still running is
// caught by the look for processes (settle).
func agyDetaches(cmd string) bool {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return true // it cannot be told
	}
	found, inner := false, false
	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Stmt:
			found = found || x.Background
		case *syntax.CoprocClause:
			found = true
		case *syntax.ProcSubst:
			found = found || x.Op == syntax.CmdOut
		case *syntax.CallExpr:
			for _, w := range x.Args {
				name := path.Base(w.Lit())
				found = found || name == "setsid"
				inner = inner || agyInner[name]
			}
		}
		return true
	})
	return found || inner && agyAmp.MatchString(cmd)
}

// agyShellHalt is why the replay cannot go on after a shell step it has run.
func agyShellHalt(r Record, unsettled bool) string {
	switch {
	case r.Exit == nil:
		return "the record has no exit status: agy moved the command to the background, where it ran on beside the later steps, or captured no result, so how far it got is unknown"
	case r.ToolError == nil || *r.ToolError:
		return "the record does not say the call ended normally"
	case r.PlainShell == nil || !*r.PlainShell:
		return "the call may have asked for a daemon or a persistent terminal, whose state reaches later calls"
	case agyDetaches(r.Command):
		return "the command may start work it does not wait for, which agy ends as the shell exits, so how far that got is unknown"
	case agyTerminal.MatchString(r.Command):
		return "the command looks for a terminal, which it had in the run and has not here"
	case agyOwn.MatchString(r.Command) || replayOwn.MatchString(r.Command):
		return "the command names something only the run's sandbox had (the CLI's variables or programs) or the replay's own folder, so it may act differently here"
	case unsettled:
		return leftRunning
	}
	return ""
}

// agyArgs names the arguments each file tool declares that were seen. Another
// may change what the call does.
var agyArgs = map[string][]string{
	agyWriteFile: {"Path", "Content", "Overwrite", "Append", "ArtifactMetadata"},
	agyEditFile:  {"Path", "Target", "Replacement", "Edits"},
}

// applyAgyTool applies an agy call that is not run_command to every replay.
// read_file reads and makes nothing. write_file and edit_file are applied where
// the result follows from the arguments and the file. manage_task lists tasks, which changes nothing; what it sends to one is not
// reproduced. Every other tool stops the replay.
func (rp *replay) applyAgyTool(r Record) (applied, error) {
	if strings.HasPrefix(r.Kind, NotRunPrefix) {
		if r.ToolError == nil || !*r.ToolError {
			return applied{halt: "the record does not say that the call ran nothing"}, nil
		}
		return applied{}, nil
	}
	if len(r.Command) > replayMaxBytes {
		return applied{halt: fmt.Sprintf("its arguments are over %d bytes", replayMaxBytes)}, nil
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal([]byte(r.Command), &args); err != nil {
		return applied{halt: "arguments are not a JSON object"}, nil
	}
	switch r.Kind {
	case agyReadFile:
		return applied{}, nil
	case agyManageTask:
		if action, _ := stringArg(args, "Action"); action != "list" || r.ToolError == nil || *r.ToolError {
			return applied{halt: "what it does to a task in the background is not reproduced"}, nil
		}
		return applied{}, nil
	case agyWriteFile, agyEditFile:
		return rp.applyAgyFile(r, args)
	}
	return applied{halt: "tool " + r.Kind + " is not replayable: what it does is not known from its record"}, nil
}

// applyAgyFile applies a write_file or edit_file call. A record
// says whether the call ended in an error: one that did changes nothing only
// when the replay sees why agy failed, since what a failure it cannot explain
// left behind is unknown.
func (rp *replay) applyAgyFile(r Record, args map[string]json.RawMessage) (applied, error) {
	if r.ToolError == nil {
		return applied{halt: "the record does not say how the call ended"}, nil
	}
	for k := range args {
		if !slices.Contains(agyArgs[r.Kind], k) {
			return applied{halt: "the argument " + k + " was not seen, so what it changes is unknown"}, nil
		}
	}
	p, refused, why := agyTarget(args)
	switch {
	case why != "":
		return applied{halt: why}, nil
	case refused && *r.ToolError:
		return applied{}, nil
	case refused:
		return applied{halt: "agy reported success for a path it was seen to refuse"}, nil
	}
	change, why := agyChangeFor(r.Kind, args)
	if why != "" {
		return applied{halt: why}, nil
	}
	if dir, long := agyBeforeLongName(p); long && r.Kind == agyWriteFile && *r.ToolError {
		// Arguments agy refuses are refused before any folder is made.
		if change(nil, false, false, "").fails != "" {
			return applied{}, nil
		}
		return rp.applyAgyFolders(dir)
	}
	for _, w := range rp.worlds() {
		h := w.host(p)
		if h == "" {
			return applied{halt: p + " is outside HOME and /tmp"}, nil
		}
		old, exists, blocked, err := lookupFile(w, h)
		if err != nil {
			return applied{halt: err.Error()}, nil
		}
		readOnly := false
		if exists {
			fi, err := os.Lstat(h)
			if err != nil {
				return applied{}, err
			}
			readOnly = fi.Mode().Perm()&0o200 == 0
		}
		_, perr := os.Lstat(filepath.Dir(h))
		c := change(old, exists, readOnly, blocked)
		switch {
		case c.unsupported != "":
			return applied{halt: c.unsupported}, nil
		case *r.ToolError && r.Kind == agyWriteFile && blocked == "" && perr != nil:
			return applied{halt: "agy reported an error and a folder on the way is missing, which it may have made before failing"}, nil
		case *r.ToolError && c.fails != "":
			continue // agy failed for this reason and left the file alone
		case *r.ToolError:
			return applied{halt: "agy reported an error, yet the change applies here: whether the run made it is unknown"}, nil
		case c.fails != "":
			return applied{halt: "agy reported success, yet here " + c.fails}, nil
		}
		if err := agyPut(h, c.data); err != nil {
			return applied{halt: "writing: " + err.Error()}, nil
		}
	}
	return applied{}, nil
}

// agyBeforeLongName is the folder in front of the first name of p that is over
// the 255 bytes a Linux filesystem takes, and whether p has such a name.
func agyBeforeLongName(p string) (string, bool) {
	parts := strings.Split(path.Clean(p), "/")
	for i, part := range parts {
		if len(part) > 255 {
			return strings.Join(parts[:i], "/"), true
		}
	}
	return "", false
}

// applyAgyFolders leaves what agy was seen to leave when it cannot write a
// file because a name on the way is too long: the folders in front of that
// name, made before the call fails. Behind a parent that is not a folder
// nothing is made.
func (rp *replay) applyAgyFolders(dir string) (applied, error) {
	for _, w := range rp.worlds() {
		h := w.host(dir)
		if h == "" {
			return applied{halt: dir + " is outside HOME and /tmp"}, nil
		}
		_, exists, blocked, err := lookupFile(w, h)
		if err != nil {
			return applied{halt: err.Error()}, nil
		}
		if exists || blocked != "" {
			continue // a file is in the way, or the folder is already there
		}
		if err := os.MkdirAll(h, 0o755); err != nil {
			return applied{halt: "writing: " + err.Error()}, nil
		}
	}
	return applied{}, nil
}

// agyPut writes data to h as agy was seen to: in place, so an existing file
// keeps its mode and its other names, and otherwise as a new file in new
// folders: it asks for 0644 and 0755, less what the umask takes. The record
// does not hold the run's umask, so the replay's own applies, as it does to
// what the shell makes. lookupFile has seen that no symlink is on the way.
func agyPut(h string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(h), 0o755); err != nil {
		return err
	}
	return os.WriteFile(h, data, 0o644)
}

// agyTarget is the file a call names. agy takes an absolute path or a
// file:/// URL and cleans it as text, as world.host then does; it follows
// links, which the replay stops at. refused says agy was seen to fail on what
// is given, and why says the replay cannot tell what it does.
func agyTarget(args map[string]json.RawMessage) (p string, refused bool, why string) {
	p, ok := stringArg(args, "Path")
	switch {
	case !ok || p == "" || strings.ContainsRune(p, 0):
		return "", false, "no Path the replay can read"
	case strings.HasPrefix(p, "file:///") && !strings.ContainsAny(p, "?#"):
		u, err := url.PathUnescape(strings.TrimPrefix(p, "file://"))
		if err != nil || strings.ContainsRune(u, 0) {
			return "", false, "the file: URL does not decode"
		}
		return u, false, ""
	case strings.HasPrefix(p, "file:"):
		return "", false, "what agy does with this file: URL is not reproduced"
	case !path.IsAbs(p):
		return "", true, ""
	}
	return p, false, ""
}

// agyPlain reports whether agy was seen to keep s as it is: writing over or
// editing a file it converts CR line endings, keeps a byte order mark and
// transcodes other encodings. A byte that is not UTF-8 reads as U+FFFD here,
// so it is refused with that rune.
func agyPlain(s string) bool {
	return !strings.ContainsAny(s, "\r\x00\ufeff\ufffd")
}

// boolArg is the argument k when it is a JSON boolean, or false when it is
// absent.
func boolArg(args map[string]json.RawMessage, k string) (value, ok bool) {
	switch string(args[k]) {
	case "true":
		return true, true
	case "false", "":
		return false, true
	}
	return false, false
}

// agyChange is what a call does to what is at its path.
type agyChange func(old []byte, exists, readOnly bool, blocked string) fileChange

// agyNotPlain stops the replay at a file agy may not leave as the text says.
const agyNotPlain = "the file is not plain UTF-8 text with LF line endings, which agy was not seen to keep"

// agyChangeFor reads the arguments of a write_file or edit_file call and
// returns what it does to a file, or why they cannot be replayed.
func agyChangeFor(kind string, args map[string]json.RawMessage) (agyChange, string) {
	if kind == agyEditFile {
		return agyEditChange(args)
	}
	content, ok := stringArg(args, "Content")
	overwrite, ok1 := boolArg(args, "Overwrite")
	extend, ok2 := boolArg(args, "Append")
	if !ok || !ok1 || !ok2 {
		return nil, "Content, Overwrite or Append is missing or of another type"
	}
	if !agyPlain(content) {
		return nil, "the content holds what agy was not seen to write as given (CR, NUL, a byte order mark or a replaced character)"
	}
	_, artifact := args["ArtifactMetadata"]
	return func(old []byte, exists, readOnly bool, blocked string) fileChange {
		switch {
		case artifact:
			return fileChange{fails: "agy takes ArtifactMetadata only in its own folder"}
		case overwrite && extend:
			return fileChange{fails: "Overwrite and Append are both set"}
		case blocked != "":
			return fileChange{fails: blocked}
		case readOnly:
			return fileChange{fails: "the file is read-only"}
		case exists && !overwrite && !extend:
			return fileChange{fails: "the file exists and neither Overwrite nor Append is set"}
		case !agyPlain(string(old)):
			return fileChange{unsupported: agyNotPlain}
		case !extend:
			return fileChange{data: []byte(content)}
		case len(old) > 0 && old[len(old)-1] != '\n':
			return fileChange{data: []byte(string(old) + "\n" + content)}
		}
		return fileChange{data: []byte(string(old) + content)}
	}, ""
}

// agyEdit is one replacement an edit_file call asks for.
type agyEdit struct{ target, with string }

// agyEditList reads what an edit_file call replaces: each item of Edits, or
// else the one Target and Replacement. refused says why agy refuses the
// arguments, and why says the replay cannot tell what it does.
func agyEditList(args map[string]json.RawMessage) (edits []agyEdit, refused, why string) {
	_, single := args["Target"]
	_, with := args["Replacement"]
	if raw, ok := args["Edits"]; ok {
		var items []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil || items == nil {
			return nil, "", "Edits is not a list"
		}
		for _, item := range items {
			target, ok1 := stringArg(item, "Target")
			replacement, ok2 := stringArg(item, "Replacement")
			if !ok1 || !ok2 || target == "" || len(item) != 2 {
				return nil, "", "an item of Edits is not a Target with a Replacement"
			}
			edits = append(edits, agyEdit{target, replacement})
		}
		if len(edits) > 0 {
			if single || with {
				return nil, "Edits comes with Target or Replacement", ""
			}
			return edits, "", ""
		}
	}
	target, ok1 := stringArg(args, "Target")
	replacement, ok2 := stringArg(args, "Replacement")
	switch {
	case single && !ok1 || with && !ok2:
		return nil, "", "Target or Replacement is not a string"
	case target == "":
		return nil, "Target is empty", ""
	case !with:
		return nil, "Replacement is missing", ""
	}
	return []agyEdit{{target, replacement}}, "", ""
}

// agyEditChange is what an edit_file call does. Every occurrence of each
// target is found in the file as it was, from the left without overlapping,
// and all are replaced or none: a target that is not there, or two that
// overlap, change nothing. The same edit given twice counts once. No newline
// is added or taken.
func agyEditChange(args map[string]json.RawMessage) (agyChange, string) {
	edits, refused, why := agyEditList(args)
	if why != "" {
		return nil, why
	}
	for _, e := range edits {
		if !agyPlain(e.target) || !agyPlain(e.with) {
			return nil, "the edit holds what agy was not seen to write as given (CR, NUL, a byte order mark or a replaced character)"
		}
	}
	return func(old []byte, exists, readOnly bool, blocked string) fileChange {
		switch {
		case refused != "":
			return fileChange{fails: refused}
		case !exists: // a folder, or a path through a file, included
			return fileChange{fails: "the file does not exist"}
		case readOnly:
			return fileChange{fails: "the file is read-only"}
		case !agyPlain(string(old)):
			return fileChange{unsupported: agyNotPlain}
		}
		s := string(old)
		type span struct {
			from, to int
			with     string
		}
		var spans []span
		seen := map[agyEdit]bool{}
		for _, e := range edits {
			if seen[e] {
				continue
			}
			seen[e] = true
			n := len(spans)
			for at := 0; ; {
				i := strings.Index(s[at:], e.target)
				if i < 0 {
					break
				}
				at += i + len(e.target)
				spans = append(spans, span{at - len(e.target), at, e.with})
				if len(spans) > replayMaxBytes {
					return fileChange{unsupported: "the edit replaces too much to reproduce"}
				}
			}
			if len(spans) == n {
				return fileChange{fails: "a Target is not in the file"}
			}
		}
		slices.SortFunc(spans, func(a, b span) int { return a.from - b.from })
		var out strings.Builder
		end := 0
		for _, sp := range spans {
			if sp.from < end {
				return fileChange{fails: "two edits overlap"}
			}
			out.WriteString(s[end:sp.from])
			out.WriteString(sp.with)
			end = sp.to
			if out.Len() > replayMaxBytes {
				return fileChange{unsupported: "the edit replaces too much to reproduce"}
			}
		}
		out.WriteString(s[end:])
		return fileChange{data: []byte(out.String())}
	}, ""
}
