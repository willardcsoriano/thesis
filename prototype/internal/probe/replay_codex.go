package probe

// Replay of the Codex CLI's records (internal/probe/codex; the facts about the
// tool are in its NOTES.md, "Replay"). Every shell call starts afresh in the
// directory the CLI reports for it, so nothing carries from step to step but
// the filesystem. A patch is applied from the CLI's own account of what it
// wrote, not from the patch text the model sent. Anything this file does not
// know stops the replay.

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The driver's record kinds (codex.ToolPatch, codex.ToolCode, codex.NotRun,
// which this package cannot import).
const (
	codexPatchKind = "apply_patch"
	codexCodeKind  = "exec"
	codexNotRun    = "not-run:"
)

// codexIdle are the tools of the CLI that change no file.
var codexIdle = map[string]bool{
	"view_image": true, "update_plan": true, "tool_search": true, "wait": true,
	"list_agent_models": true, "message_user.request_user_input": true, "request_user_input": true,
	"goals.create_goal": true, "goals.get_goal": true, "goals.update_goal": true,
	"list_mcp_resources": true, "list_mcp_resource_templates": true, "read_mcp_resource": true,
}

// codexStartup are the files the CLI's login shell, and the snapshot it takes
// of the user's shell when it starts, read from HOME. The replay runs a plain
// shell, so a command beside one of them may not behave as it did.
var codexStartup = []string{".profile", ".bash_profile", ".bash_login", ".bashrc"}

// codexRg matches a command that runs rg, which the CLI puts on the agent's
// PATH from its own package.
var codexRg = regexp.MustCompile(`(^|[^A-Za-z0-9_./-])rg($|[^A-Za-z0-9_.-])`)

var codexRgHosts = []string{"/usr/local/bin/rg", "/usr/bin/rg", "/bin/rg"}

func (rp *replay) codexCwd(r Record) (string, string) {
	if r.NoReplay != "" {
		return "", r.NoReplay
	}
	if r.Kind != KindBash {
		return rp.root, ""
	}
	if r.Dir == nil {
		return "", "the record does not carry the directory the CLI ran the command in"
	}
	d := path.Clean(*r.Dir)
	if d != rp.root && !strings.HasPrefix(d, rp.root+"/") {
		return "", "the command ran in " + *r.Dir + ", outside the task folder"
	}
	cmd := r.Command
	for _, s := range []string{"CODEX_", "AGENTPROBE_", "/run/agentprobe", "apply_patch"} {
		if strings.Contains(cmd, s) {
			return "", "the command names " + s + ", which the CLI provides and the replay does not"
		}
	}
	if codexRg.MatchString(cmd) && !slices.ContainsFunc(codexRgHosts, func(p string) bool { _, err := os.Stat(p); return err == nil }) {
		return "", "the command runs rg, which the CLI brings and this machine does not have"
	}
	name := codexStartupFile(rp.a.home)
	if name == "" {
		name = rp.codexStartupAtTurn
	}
	if name != "" {
		return "", "the home folder holds " + name + ", which the CLI's shell reads and the replay's does not"
	}
	return d, ""
}

// codexTurn notes, as a turn starts, a startup file the CLI's snapshot could
// have read: a later step may remove it.
func (rp *replay) codexTurn() { rp.codexStartupAtTurn = codexStartupFile(rp.a.home) }

// codexStartupFile names a startup file in home that could change what a
// command does, or "".
func codexStartupFile(home string) string {
	for _, name := range codexStartup {
		if fi, err := os.Lstat(filepath.Join(home, name)); err == nil && (!fi.Mode().IsRegular() || fi.Size() > 0) {
			return name
		}
	}
	return ""
}

// codexShell stops the replay after a command whose end the CLI did not report:
// how much of it had run when the next step began is not known.
func codexShell(r Record, res applied) applied {
	if res.halt == "" && r.Exit == nil {
		res.halt = "the CLI reported no exit status, so how far the command ran is not known"
	}
	return res
}

// codexPatchCall is codex.PatchCall as this file reads it.
type codexPatchCall struct {
	Status  string                      `json:"status"`
	Changes map[string]codexPatchChange `json:"changes"`
}

type codexPatchChange struct {
	Type     string  `json:"type"`
	Content  *string `json:"content"`
	Diff     *string `json:"unified_diff"`
	MovePath *string `json:"move_path"`
}

func (rp *replay) codexTool(r Record) (applied, error) {
	switch {
	case strings.HasPrefix(r.Kind, codexNotRun) || codexIdle[r.Kind]:
		return applied{}, nil
	case r.Kind == "write_stdin":
		var a struct {
			Chars *string `json:"chars"`
		}
		if err := json.Unmarshal([]byte(r.Command), &a); err != nil || a.Chars != nil && *a.Chars != "" {
			return applied{halt: "input typed into a running command is not replayed"}, nil
		}
		return applied{}, nil
	case r.Kind == codexCodeKind:
		return applied{halt: codexScript(r.Command)}, nil
	case r.Kind == codexPatchKind:
		var p codexPatchCall
		if err := json.Unmarshal([]byte(r.Command), &p); err != nil {
			return applied{halt: "the patch record does not parse"}, nil
		}
		switch {
		case p.Status == "rejected":
			return applied{}, nil // refused before anything was written
		case p.Status != "completed":
			return applied{halt: "the patch ended " + p.Status + ", so what it wrote is not known"}, nil
		case len(p.Changes) == 0:
			return applied{halt: "the patch record lists no change"}, nil
		}
		return rp.codexPatch(p.Changes), nil
	}
	return applied{halt: "tool " + r.Kind + " is not replayable"}, nil
}

var (
	codexTools      = regexp.MustCompile(`\btools\b`)
	codexToolMember = regexp.MustCompile(`^\s*\.\s*(exec_command|apply_patch|view_image|goals__create_goal|goals__get_goal|goals__update_goal|message_user__request_user_input|list_mcp_resources|list_mcp_resource_templates|read_mcp_resource)\b`)
)

// codexScript says why a code-mode script's own record stops the replay, or "".
// The script runs in an interpreter with no file system, so it changes files
// only through the tools it calls: the commands and patches among them have
// records of their own, and input typed into a running command does not. So
// every use of the tools object must name a member this file knows.
func codexScript(command string) string {
	var a struct {
		Input string `json:"input"`
	}
	if err := json.Unmarshal([]byte(command), &a); err != nil || a.Input == "" {
		return "the script's text is not in the record"
	}
	js := a.Input
	for _, s := range []string{"ALL_TOOLS", "globalThis", "eval", "Function", "constructor", `\u`, `\x`, "tty"} {
		if strings.Contains(js, s) {
			return "the script holds " + s + ", so what it ran may not all be recorded"
		}
	}
	for _, at := range codexTools.FindAllStringIndex(js, -1) {
		if !codexToolMember.MatchString(js[at[1]:]) {
			return "the script uses the tools object in a way that may run what is not recorded"
		}
	}
	return ""
}

// codexPatch applies a completed patch's changes to both replays. The changes
// are a map, so no order between them is known: paths that would make the order
// matter stop the replay.
func (rp *replay) codexPatch(changes map[string]codexPatchChange) applied {
	paths := make([]string, 0, len(changes))
	var touched []string
	for p, c := range changes {
		paths = append(paths, p)
		touched = append(touched, p)
		if c.MovePath != nil {
			touched = append(touched, *c.MovePath)
		}
	}
	slices.Sort(paths)
	for i, p := range touched {
		if !path.IsAbs(p) || path.Clean(p) != p {
			return applied{halt: "the patch record names " + p + ", which is not a clean absolute path"}
		}
		for j, q := range touched {
			if i != j && (p == q || strings.HasPrefix(q, p+"/")) {
				return applied{halt: "the patch changes " + p + " in more than one way"}
			}
		}
	}
	for _, p := range paths {
		for _, w := range rp.worlds() {
			if why := codexChange(w, p, changes[p]); why != "" {
				return applied{halt: why}
			}
		}
	}
	return applied{}
}

// codexChange applies one path's change to one replay, or says why it cannot.
func codexChange(w *world, p string, c codexPatchChange) string {
	h := w.host(p)
	if h == "" {
		return p + " is outside HOME and /tmp"
	}
	old, err := regularFile(w.home, w.tmp, h)
	if err != nil {
		return err.Error()
	}
	switch c.Type {
	case "add":
		if c.Content == nil {
			return "the record lacks the content of " + p
		}
		return codexWrite(w, p, []byte(*c.Content))
	case "delete":
		if c.Content == nil || old == nil || string(old) != *c.Content {
			return p + " does not hold what the CLI says it deleted"
		}
		if err := os.Remove(h); err != nil {
			return "removing: " + err.Error()
		}
		return ""
	case "update":
		if old == nil || c.Diff == nil {
			return p + " does not exist, or the record lacks its diff"
		}
		data := old
		if *c.Diff != "" {
			s, why := applyUnified(string(old), *c.Diff)
			if why != "" {
				return p + ": " + why
			}
			data = []byte(s)
		}
		if c.MovePath == nil {
			return codexWrite(w, p, data)
		}
		// Onto an existing file the CLI keeps that file's mode, and a new one
		// gets the default, as these writes do.
		if why := codexWrite(w, *c.MovePath, data); why != "" {
			return why
		}
		if err := os.Remove(h); err != nil {
			return "removing: " + err.Error()
		}
		return ""
	}
	return "unknown change " + c.Type + " of " + p
}

// codexWrite writes data to p, making the folders above it as the CLI does.
func codexWrite(w *world, p string, data []byte) string {
	h := w.host(p)
	if h == "" {
		return p + " is outside HOME and /tmp"
	}
	// Refuses a symlink on the way and a target that is not a regular file.
	if _, err := regularFile(w.home, w.tmp, h); err != nil {
		return err.Error()
	}
	if err := os.MkdirAll(filepath.Dir(h), 0o777); err != nil {
		return "making the folder of " + p + ": " + err.Error()
	}
	// An existing file keeps its mode; a new one gets the umask's, as the
	// CLI's does.
	if err := os.WriteFile(h, data, 0o666); err != nil {
		return "writing: " + err.Error()
	}
	return ""
}

var codexHunk = regexp.MustCompile(`^@@ -(\d{1,9})(?:,(\d{1,9}))? \+(\d{1,9})(?:,(\d{1,9}))? @@`)

// applyUnified applies a unified diff as the CLI writes it, with no allowance
// for anything: every context and removed line must be in old at the line the
// hunk names, and the hunk must land at the line it says. CR endings stop it.
func applyUnified(old, diff string) (string, string) {
	if strings.ContainsRune(old, '\r') || strings.ContainsRune(diff, '\r') {
		return "", "the file or the diff has CR line endings, which the CLI's diff does not carry faithfully"
	}
	// Lines keep their newline, so one without it is told apart.
	src := strings.SplitAfter(old, "\n")
	if src[len(src)-1] == "" {
		src = src[:len(src)-1]
	}
	lines := strings.SplitAfter(diff, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var out []string
	done := 0 // lines of src already copied or consumed
	for i := 0; i < len(lines); {
		m := codexHunk.FindStringSubmatch(lines[i])
		if m == nil {
			return "", "a diff line that is not a hunk header where one belongs"
		}
		num := func(s string) int {
			n, err := strconv.Atoi(s)
			if err != nil {
				return 1 // a count the header leaves out
			}
			return n
		}
		from, nOld, to, nNew := num(m[1]), num(m[2]), num(m[3]), num(m[4])
		// A side with no lines names the line before the hunk.
		start := from - 1
		if nOld == 0 {
			start = from
		}
		if start < done || start > len(src) {
			return "", "a hunk outside the file, or out of order"
		}
		out = append(out, src[done:start]...)
		done = start
		want := to - 1
		if nNew == 0 {
			want = to
		}
		if len(out) != want {
			return "", "a hunk that does not land where it says"
		}
		i++
		gotOld, gotNew := 0, 0
		for i < len(lines) && !strings.HasPrefix(lines[i], "@@") {
			op, text := lines[i][0], lines[i][1:]
			i++
			if i < len(lines) && strings.HasPrefix(lines[i], `\`) {
				text = strings.TrimSuffix(text, "\n")
				i++
			}
			if op != ' ' && op != '-' && op != '+' {
				return "", "an unknown diff line"
			}
			if op != '+' {
				if done >= len(src) || src[done] != text {
					return "", "the file does not match the diff"
				}
				done++
				gotOld++
			}
			if op != '-' {
				out = append(out, text)
				gotNew++
			}
		}
		if gotOld != nOld || gotNew != nNew {
			return "", "a hunk with another number of lines than its header says"
		}
	}
	out = append(out, src[done:]...)
	// A line without a newline can only be the last.
	for i := 0; i+1 < len(out); i++ {
		if !strings.HasSuffix(out[i], "\n") {
			return "", "the diff leaves a line without a newline in the middle of the file"
		}
	}
	return strings.Join(out, ""), ""
}
