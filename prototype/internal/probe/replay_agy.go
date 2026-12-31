package probe

// Replay rules for the Antigravity CLI (AgentAgy). Each was observed in
// sandboxed runs of agy 1.4.0 against a fake endpoint;
// internal/probe/agy/NOTES.md, "What replay relies on", lists them. The CLI
// is a closed binary, so there is no source to read, and whatever was not
// seen stops the replay. In short: every shell call is a new bash -c in the
// Cwd it names, on a terminal, and whatever it leaves in its process group is
// ended as the shell exits; view_file changes nothing; write_to_file and
// replace_file_content follow from their arguments and the file, except where
// this file stops; and the calls of a reply run one after another.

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
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

const (
	agyViewFile   = "view_file"
	agyWriteFile  = "write_to_file"
	agyReplace    = "replace_file_content"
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
var agyTerminal = regexp.MustCompile(`\btty\b|\bstty\b|\btput\b|\bisatty\b|/dev/tty|/dev/pts|(\[\[?|\btest)\s+(!\s+)?-t\b`)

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

// agyCwd is the directory a shell call runs in: its Cwd, "" and relative ones
// from the workspace. agy resolves it by following links, .. included, so only
// a path where that cannot differ from the text is taken.
func (rp *replay) agyCwd(r Record) (string, string) {
	if r.Dir == nil {
		return "", "the record does not carry the call's Cwd, so its directory is unknown"
	}
	d := *r.Dir
	no := func(why string) (string, string) { return "", "Cwd " + d + ": " + why }
	switch {
	case d == "":
		return rp.root, ""
	case strings.ContainsRune(d, 0) || strings.HasPrefix(d, "~") || strings.Contains(d, ":/"):
		return no("not a plain path, and agy was not seen to enter one such")
	}
	if !path.IsAbs(d) {
		d = rp.root + "/" + d
	}
	if parts := strings.Split(d, "/"); slices.Contains(parts, ".") || slices.Contains(parts, "..") {
		return no("agy resolves . and .. as the filesystem does, which is not reproduced")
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
// programs do, hangups ignored, and the locale of the run's sandbox.
// agy ends what is left of the call as its shell exits, so settling looks once
// and gives nothing time to finish.
func agyScript(cwd, tz string) string {
	return scriptHead(cwd, tz) +
		"unset LANGUAGE ${!LC_@}; export LANG=C.UTF-8 TERM=dumb USER=agent LOGNAME=agent SHELL=/bin/bash ANTIGRAVITY_AGENT=1" +
		" PAGER=cat GIT_PAGER=cat GIT_EDITOR=false HGEDITOR=false JJ_EDITOR=false JJ_PAGER=cat; trap '' HUP; " +
		settle(`IFS= read -r -d '' c < `+replayCtl+`/cmd; /bin/bash -c "$c" bash`, 1)
}

// agyAmp is a & that ends a statement put in the background, as far as text
// tells: not &&, not a redirection, not |&.
var agyAmp = regexp.MustCompile(`(^|[^&<>|;])&($|[^&>])`)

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
			found = found || x.Background || x.Coprocess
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
	agyWriteFile: {"TargetFile", "CodeContent", "Overwrite", "Append", "Description", "ArtifactMetadata", "toolAction", "toolSummary"},
	agyReplace: {"TargetFile", "TargetContent", "ReplacementContent", "AllowMultiple", "StartLine", "EndLine", "Instruction", "Description",
		"TargetLintErrorIds", "toolAction", "toolSummary"},
}

// applyAgyTool applies an agy call that is not run_command to every replay.
// view_file reads and makes nothing. write_to_file and replace_file_content
// are applied where the result follows from the arguments and the file.
// manage_task lists tasks, which changes nothing; what it sends to one is not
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
	case agyViewFile:
		return applied{}, nil
	case agyManageTask:
		if action, _ := stringArg(args, "Action"); action != "list" || r.ToolError == nil || *r.ToolError {
			return applied{halt: "what it does to a task in the background is not reproduced"}, nil
		}
		return applied{}, nil
	case agyWriteFile, agyReplace:
		return rp.applyAgyFile(r, args)
	}
	return applied{halt: "tool " + r.Kind + " is not replayable: what it does is not known from its record"}, nil
}

// applyAgyFile applies a write_to_file or replace_file_content call. A record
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
	p, refused, why := agyTarget(r.Kind, args)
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
		parent, perr := os.Lstat(filepath.Dir(h))
		c := change(old, exists, readOnly, blocked)
		switch {
		case c.unsupported != "":
			return applied{halt: c.unsupported}, nil
		case *r.ToolError && r.Kind == agyWriteFile && blocked == "" && (perr != nil || !parent.IsDir()):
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
// file:/// URL and cleans it as text, links and all; refused says it was seen
// to fail on what is given, and why says the replay cannot tell what it does.
func agyTarget(kind string, args map[string]json.RawMessage) (p string, refused bool, why string) {
	p, ok := stringArg(args, "TargetFile")
	switch {
	case !ok || p == "" || strings.ContainsRune(p, 0):
		return "", false, "no TargetFile the replay can read"
	case kind == agyWriteFile && strings.HasPrefix(p, "file:///") && !strings.ContainsAny(p, "?#"):
		u, err := url.PathUnescape(strings.TrimPrefix(p, "file://"))
		if err != nil || strings.ContainsRune(u, 0) {
			return "", false, "the file: URL does not decode"
		}
		return path.Clean(u), false, ""
	case strings.HasPrefix(p, "file:"):
		return "", false, "what agy does with this file: URL is not known"
	case !path.IsAbs(p):
		return "", true, ""
	}
	return path.Clean(p), false, ""
}

// agyPlain reports whether agy was seen to keep s as it is: it drops a byte
// order mark, transcodes other encodings and converts CR line endings.
func agyPlain(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsAny(s, "\r\x00\ufeff\ufffd")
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

// agyEndLine gives s the final newline agy gives a file it writes: none when
// the file it replaces was not empty and had none, and otherwise one.
func agyEndLine(s string, old []byte) string {
	switch {
	case len(old) > 0 && old[len(old)-1] != '\n':
		return strings.TrimSuffix(s, "\n")
	case s != "" && !strings.HasSuffix(s, "\n"):
		return s + "\n"
	}
	return s
}

// agyChange is what a call does to what is at its path.
type agyChange func(old []byte, exists, readOnly bool, blocked string) fileChange

// agyChangeFor reads the arguments of a write_to_file or replace_file_content
// call and returns what it does to a file, or why they cannot be replayed.
func agyChangeFor(kind string, args map[string]json.RawMessage) (agyChange, string) {
	if kind == agyWriteFile {
		content, ok := stringArg(args, "CodeContent")
		overwrite, ok1 := boolArg(args, "Overwrite")
		extend, ok2 := boolArg(args, "Append")
		if !ok || !ok1 || !ok2 {
			return nil, "CodeContent, Overwrite or Append is missing or of another type"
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
			case content == "":
				return fileChange{fails: "the content is empty"}
			case blocked != "":
				return fileChange{fails: blocked}
			case readOnly:
				return fileChange{fails: "the file is read-only"}
			case exists && !overwrite && !extend:
				return fileChange{fails: "the file exists and neither Overwrite nor Append is set"}
			case !agyPlain(string(old)):
				return fileChange{unsupported: "the file is not plain UTF-8 text with LF line endings, which agy was not seen to keep"}
			case !extend:
				return fileChange{data: []byte(agyEndLine(content, old))}
			case len(old) > 0 && old[len(old)-1] != '\n':
				return fileChange{data: []byte(string(old) + "\n" + strings.TrimSuffix(content, "\n"))}
			}
			return fileChange{data: []byte(string(old) + agyEndLine(content, nil))}
		}, ""
	}
	target, ok1 := stringArg(args, "TargetContent")
	with, ok2 := stringArg(args, "ReplacementContent")
	if !ok1 || !ok2 {
		return nil, "TargetContent or ReplacementContent is missing or not a string"
	}
	if !agyPlain(target) || !agyPlain(with) {
		return nil, "the edit holds what agy was not seen to write as given (CR, NUL, a byte order mark or a replaced character)"
	}
	p, _ := stringArg(args, "TargetFile")
	return func(old []byte, exists, readOnly bool, blocked string) fileChange {
		s := string(old)
		at := strings.Index(s, target)
		switch {
		case blocked != "":
			return fileChange{fails: blocked}
		case !exists:
			return fileChange{fails: "the file does not exist"}
		case readOnly:
			return fileChange{fails: "the file is read-only"}
		case strings.HasSuffix(p, ".ipynb"):
			return fileChange{fails: "agy does not edit a notebook with this tool"}
		case s == "":
			return fileChange{fails: "the file is empty"}
		case target == "":
			return fileChange{fails: "TargetContent is empty"}
		case !agyPlain(s):
			return fileChange{unsupported: "the file is not plain UTF-8 text with LF line endings, which agy was not seen to keep"}
		case at < 0:
			return fileChange{fails: "TargetContent is not in the file"}
		case strings.LastIndex(s, target) != at:
			// With several, which are replaced turns on the line range and
			// AllowMultiple.
			return fileChange{unsupported: "TargetContent occurs more than once, where what agy replaces is not reproduced"}
		}
		return fileChange{data: []byte(agyEndLine(s[:at]+with+s[at+len(target):], old))}
	}, ""
}
