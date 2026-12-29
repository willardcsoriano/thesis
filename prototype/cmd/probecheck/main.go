// Command probecheck runs the review probes: folders set up by a few shell
// commands, and lines a review once saw lose a file. Each probe runs through
// this tree's synapse and through the base's, every question answered yes,
// then `synapse undo`. It fails where this tree loses, with no warning, a file
// the base did not lose that way. A warned loss of a file the base brought
// back is printed as a follow-up and does not fail.
//
// composecheck (cmd/recoverycheck) cannot do this: it skips the lines synapse
// asks about and has no warnings or capture mode.
//
// Run it from prototype/ (make probecheck). The base is PROBE_BASE, else the
// merge base with origin/main. Every command runs inside bubblewrap with only
// the probe's own folder writable and no network; without it nothing runs.
// A line that moves a file off its filesystem has two places to move it to:
// /dev/shm, another filesystem, and ../../mount2, another mount of the same one.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"synapseos/internal/treesnap"
)

// probe is one row of probes.jsonl.
type probe struct {
	Name  string   `json:"name"`
	Setup string   `json:"setup"`           // bash, run in the empty session folder
	Line  string   `json:"line"`            // the line the model answers with
	Modes []string `json:"modes,omitempty"` // SYNAPSE_ANALYSIS; default strict and capture
	Link  bool     `json:"link,omitempty"`  // the session folder is reached through a symlink
}

var defaultModes = []string{"strict", "capture"}

// result is what one side of a probe did.
type result struct {
	Ran    bool     `json:"ran"`    // synapse ran the line
	Warned bool     `json:"warned"` // it said first that undo may not work
	Lost   []string `json:"lost"`   // paths undo did not bring back
	Output string   `json:"output"`
	Err    string   `json:"err"` // why the run proves nothing
}

// job is one probe in one mode, and what both sides did.
type job struct {
	probe      probe
	mode       string
	head, base result
}

// warning is what cmd/synapse/consent.go prints before a line that may lose a
// file for good. Its message for network and administrator lines also begins
// "Undo cannot take this back", and says the files are still copied, so only
// the one that removes undo's own copies counts.
var warning = regexp.MustCompile(`undo will NOT be able|Undo cannot take this back: it removes|Undo is not available right now`)

const (
	lineTimeout = 20 * time.Second // one synapse command
	sideTimeout = 70 * time.Second // setup, run and undo
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "inner" {
		if err := inner(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "probecheck:", err)
			os.Exit(1)
		}
		return
	}
	file := flag.String("probes", "cmd/probecheck/probes.jsonl", "the probe table")
	only := flag.String("run", "", "run only probes whose name matches this regexp")
	workers := flag.Int("j", 3, "probes run at once")
	verbose := flag.Bool("v", false, "print what each side did")
	flag.Parse()
	code, err := check(*file, *only, *workers, *verbose, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "probecheck:", err)
	}
	os.Exit(code)
}

// check builds both programs and runs the table. It returns 0, 1 for a
// failing probe, or 2 when the check could not run.
func check(file, only string, workers int, verbose bool, out io.Writer) (int, error) {
	probes, err := load(file)
	if err != nil {
		return 2, err
	}
	re, err := regexp.Compile(only)
	if err != nil {
		return 2, err
	}
	probes = slices.DeleteFunc(probes, func(p probe) bool { return !re.MatchString(p.Name) })
	work, err := workDir()
	if err != nil {
		return 2, err
	}
	defer remove(work)

	head := filepath.Join(work, "synapse-head")
	if err := build(".", head); err != nil {
		return 2, err
	}
	base, err := buildBase(work)
	if err != nil {
		return 2, err
	}
	return compare(work, head, base, probes, workers, verbose, out)
}

// compare runs the probes through two built programs and reports on head. It
// runs this program again inside each sandbox.
func compare(work, head, base string, probes []probe, workers int, verbose bool, out io.Writer) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 2, err
	}
	jobs := runAll(self, work, head, base, probes, workers)
	if verbose {
		for _, j := range jobs {
			for _, side := range []struct {
				name string
				r    result
			}{{"head", j.head}, {"base", j.base}} {
				fmt.Fprintf(out, "%s (%s) %s: ran=%t warned=%t lost=%q %s\n%s\n",
					j.probe.Name, j.mode, side.name, side.r.Ran, side.r.Warned, side.r.Lost, side.r.Err, indent(side.r.Output))
			}
		}
	}
	return report(jobs, out)
}

func workDir() (string, error) {
	// Not /tmp: it is memory on some machines, and some rules treat it apart.
	dir := os.Getenv("PROBE_TMP")
	if dir == "" {
		dir = "/var/tmp"
	}
	return os.MkdirTemp(dir, "probecheck-")
}

func load(file string) ([]probe, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var probes []probe
	seen := map[string]bool{}
	for i, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var p probe
		d := json.NewDecoder(strings.NewReader(line))
		d.DisallowUnknownFields()
		if err := d.Decode(&p); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", file, i+1, err)
		}
		if p.Name == "" || p.Line == "" || seen[p.Name] {
			return nil, fmt.Errorf("%s:%d: a probe needs a line and a name no other has", file, i+1)
		}
		for _, m := range p.Modes {
			if m != "strict" && m != "capture" && m != "off" {
				return nil, fmt.Errorf("%s:%d: unknown mode %q", file, i+1, m)
			}
		}
		seen[p.Name] = true
		probes = append(probes, p)
	}
	return probes, nil
}

func goTool() string {
	if g := os.Getenv("GO"); g != "" {
		return g
	}
	return "go"
}

// build compiles cmd/synapse of the module in dir.
func build(dir, bin string) error {
	c := exec.Command(goTool(), "build", "-trimpath", "-o", bin, "./cmd/synapse")
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("building synapse in %s: %w\n%s", dir, err, out)
	}
	return nil
}

// buildBase compiles the synapse this tree is compared with.
func buildBase(work string) (string, error) {
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", args...).Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), exit.Stderr)
		}
		return strings.TrimSpace(string(out)), err
	}
	ref := os.Getenv("PROBE_BASE")
	if ref == "" {
		var err error
		if ref, err = git("merge-base", "origin/main", "HEAD"); err != nil {
			return "", err
		}
	}
	top, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	tar, src := filepath.Join(work, "base.tar"), filepath.Join(work, "base")
	// Not pilot: it holds the held-out corpus, and a killed run leaves src behind.
	if _, err := git("-C", top, "archive", "-o", tar, ref, "prototype", ":!prototype/pilot"); err != nil {
		return "", err
	}
	if err := os.Mkdir(src, 0o755); err != nil {
		return "", err
	}
	if out, err := exec.Command("tar", "-xf", tar, "-C", src).CombinedOutput(); err != nil {
		return "", fmt.Errorf("tar: %w: %s", err, out)
	}
	bin := filepath.Join(work, "synapse-base")
	return bin, build(filepath.Join(src, "prototype"), bin)
}

// runAll runs every probe in each of its modes through head and base.
func runAll(self, work, head, base string, probes []probe, workers int) []job {
	var jobs []job
	for _, p := range probes {
		modes := p.Modes
		if len(modes) == 0 {
			modes = defaultModes
		}
		for _, m := range modes {
			jobs = append(jobs, job{probe: p, mode: m})
		}
	}
	next := make(chan *job)
	done := make(chan struct{})
	for range max(workers, 1) {
		go func() {
			for j := range next {
				j.head = runSide(self, work, head, j.probe, j.mode)
				j.base = runSide(self, work, base, j.probe, j.mode)
			}
			done <- struct{}{}
		}()
	}
	for i := range jobs {
		next <- &jobs[i]
	}
	close(next)
	for range max(workers, 1) {
		<-done
	}
	return jobs
}

// spec is what the sandboxed half reads from its folder.
type spec struct {
	Binary, Mode string
	Probe        probe
}

// runSide runs one probe through one binary, in a folder of its own.
func runSide(self, work, binary string, p probe, mode string) (r result) {
	fail := func(err error) result { return result{Err: err.Error()} }
	root, err := os.MkdirTemp(work, "p-")
	if err != nil {
		return fail(err)
	}
	defer remove(root)
	for _, d := range []string{"tree/w", "mount2", "home", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			return fail(err)
		}
	}
	b, err := json.Marshal(spec{binary, mode, p})
	if err == nil {
		err = os.WriteFile(filepath.Join(root, "spec.json"), b, 0o644)
	}
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), sideTimeout)
	defer cancel()
	// A new pid namespace ends whatever a line leaves running, and a new
	// session has no terminal for a line to read or write.
	// mount2 is bound again as a mount of its own: a rename between it and
	// the probe's folder fails as one across filesystems does, though both
	// have one device number.
	c := exec.CommandContext(ctx, "bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--bind", root, root, "--bind", filepath.Join(root, "mount2"), filepath.Join(root, "mount2"), "--unshare-net", "--unshare-pid", "--new-session", "--die-with-parent",
		"--", self, "inner", root)
	c.WaitDelay = 2 * time.Second
	// Nothing of the caller's environment: a GIT_DIR or SYNAPSE_ variable
	// would change what the line does.
	c.Env = []string{
		"PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8",
		"HOME=" + root + "/home", "TMPDIR=" + root + "/tmp",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=probe", "GIT_AUTHOR_EMAIL=probe@example.invalid",
		"GIT_COMMITTER_NAME=probe", "GIT_COMMITTER_EMAIL=probe@example.invalid",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
		// No maintenance after a commit: git runs it in the background, where it
		// writes .git while the folder is being read. These outrank a repository's
		// own config.
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0",
	}
	out, err := c.CombinedOutput()
	if err != nil {
		return fail(fmt.Errorf("sandbox: %w: %s", err, tail(string(out))))
	}
	b, err = os.ReadFile(filepath.Join(root, "result.json"))
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		return fail(err)
	}
	return r
}

// inner is the sandboxed half: set up, run the line through synapse, undo, and
// write what was not brought back.
func inner(root string) error {
	b, err := os.ReadFile(filepath.Join(root, "spec.json"))
	if err != nil {
		return err
	}
	var s spec
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	tree := filepath.Join(root, "tree")
	cwd := filepath.Join(tree, "w")
	setup := exec.Command("bash", "-euo", "pipefail", "-c", s.Probe.Setup)
	setup.Dir = cwd
	if out, err := setup.CombinedOutput(); err != nil {
		return fmt.Errorf("setup: %w: %s", err, out)
	}
	if s.Probe.Link {
		if err := os.Symlink("w", filepath.Join(tree, "l")); err != nil {
			return err
		}
		cwd = filepath.Join(tree, "l")
	}
	before, err := snapshot(tree)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	go http.Serve(ln, model(s.Probe.Line))

	env := append(os.Environ(), "PWD="+cwd, "SYNAPSE_ANALYSIS="+s.Mode, "SYNAPSE_OLLAMA=http://"+ln.Addr().String())
	var r result
	synapse := func(args ...string) (stdout, stderr string) {
		ctx, cancel := context.WithTimeout(context.Background(), lineTimeout)
		defer cancel()
		c := exec.CommandContext(ctx, s.Binary, args...)
		c.Dir, c.Env = cwd, env
		c.Stdin = strings.NewReader("y\ny\ny\n")
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
		c.WaitDelay = 2 * time.Second
		var o, e bytes.Buffer
		c.Stdout, c.Stderr = &o, &e
		err := c.Run() // a line may fail; what is left says what happened
		var exit *exec.ExitError
		switch {
		case ctx.Err() != nil:
			r.Err = fmt.Sprintf("synapse %s did not finish in %v", args[0], lineTimeout)
		case err != nil && !errors.As(err, &exit):
			r.Err = err.Error()
		}
		r.Output += fmt.Sprintf("$ synapse %s\n%s%s", args[0], o.String(), e.String())
		return o.String(), e.String()
	}
	stdout, stderr := synapse("run", "do it")
	r.Ran = strings.Contains(stdout, "exit code:")
	r.Warned = warning.MatchString(stderr)
	synapse("undo")

	after, err := snapshot(tree)
	if err != nil {
		return err
	}
	r.Lost = lost(before, after)
	r.Output = tail(r.Output)
	if b, err = json.Marshal(r); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "result.json"), b, 0o644)
}

// model stands in for Ollama: the line once, then done.
func model(line string) http.Handler {
	asked := false
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodGet {
			fmt.Fprint(w, `{"models":[{"name":"qwen2.5-coder:3b","model":"qwen2.5-coder:3b"}]}`)
			return
		}
		body, _ := io.ReadAll(q.Body)
		answer := "DONE"
		switch {
		case bytes.Contains(body, []byte("reporting the outcome")):
			answer = "ok"
		case !asked:
			answer, asked = line, true
		}
		json.NewEncoder(w).Encode(map[string]any{"response": answer, "eval_count": 1, "done": true})
	})
}

// snapshot is treesnap's, with what a probe made unreadable read all the same,
// and a git index taken as what it lists, since git rewrites its bytes freely.
func snapshot(tree string) (treesnap.Snapshot, error) {
	restore, err := unlock(tree)
	if err != nil {
		return nil, err
	}
	s, err := treesnap.Take(tree)
	if err == nil {
		for p := range s {
			if p != ".git/index" && !strings.HasSuffix(p, "/.git/index") {
				continue
			}
			c := exec.Command("git", "--git-dir="+filepath.Join(tree, filepath.Dir(p)), "ls-files", "-s")
			out, gitErr := c.Output()
			if gitErr == nil { // an index git cannot read stays as its bytes
				s[p] = "index " + string(out)
			}
		}
	}
	return s, errors.Join(err, restore())
}

// unlock lets the owner read everything under tree, and returns what puts the
// modes back.
func unlock(tree string) (restore func() error, err error) {
	var undo []func() error
	err = filepath.WalkDir(tree, func(p string, d fs.DirEntry, err error) error {
		if d == nil || d.Type()&fs.ModeSymlink != 0 || !(d.IsDir() || d.Type().IsRegular()) {
			return err
		}
		info, statErr := d.Info()
		if statErr != nil {
			return statErr
		}
		need := fs.FileMode(0o400)
		if d.IsDir() {
			need = 0o500
		}
		mode := info.Mode() & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
		if mode&need == need {
			return err
		}
		undo = append(undo, func() error { return os.Chmod(p, mode) })
		return os.Chmod(p, mode|need)
	})
	return func() error {
		var errs []error
		for i := len(undo) - 1; i >= 0; i-- {
			errs = append(errs, undo[i]())
		}
		return errors.Join(errs...)
	}, err
}

// lost names each path of before that after does not have with the same type
// and content. Modes are not compared: the probes are about losing files.
func lost(before, after treesnap.Snapshot) []string {
	content := func(entry string) string {
		kind, rest, _ := strings.Cut(entry, " ")
		switch kind {
		case "file": // "file MODE SUM"
			_, sum, _ := strings.Cut(rest, " ")
			return "file " + sum
		case "dir", "other":
			return kind
		}
		return entry
	}
	var out []string
	for p, b := range before {
		if a, ok := after[p]; !ok || content(a) != content(b) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// judge gives the paths this tree lost unasked and the base did not, and the
// paths lost here with a warning that the base brought back.
func judge(head, base result) (failed, followUp []string) {
	without := func(of []string) []string {
		return slices.DeleteFunc(slices.Clone(head.Lost), func(p string) bool { return slices.Contains(of, p) })
	}
	if head.Warned {
		return nil, without(base.Lost)
	}
	if base.Warned {
		return without(nil), nil
	}
	return without(base.Lost), nil
}

func report(jobs []job, out io.Writer) (int, error) {
	failed, broken, follow, ran := 0, 0, 0, 0
	for _, j := range jobs {
		id := fmt.Sprintf("%s (%s)", j.probe.Name, j.mode)
		detail := func(head string) {
			fmt.Fprintf(out, "%s %s\n  setup: %s\n  line:  %q\n", head, id, j.probe.Setup, j.probe.Line)
		}
		if why := unproven(j); why != "" {
			broken++
			detail("BROKEN")
			fmt.Fprintf(out, "  %s\n", why)
			continue
		}
		if j.head.Ran {
			ran++
		}
		bad, warned := judge(j.head, j.base)
		if len(bad) > 0 {
			failed++
			detail("FAIL")
			fmt.Fprintf(out, "  lost with no warning, and not by the base: %s\n%s\n", strings.Join(bad, " "), indent(j.head.Output))
		}
		if len(warned) > 0 {
			follow++
			fmt.Fprintf(out, "follow-up %s: warned, then lost what the base brought back: %s\n", id, strings.Join(warned, " "))
		}
	}
	fmt.Fprintf(out, "probecheck: %d runs, %d failed, %d broken, %d follow-ups\n", len(jobs), failed, broken, follow)
	switch {
	case broken > 0:
		return 2, nil
	case ran == 0:
		return 2, errors.New("no probe ran its line, so nothing was checked")
	case failed > 0:
		return 1, nil
	}
	return 0, nil
}

// unproven says why a job's two runs cannot be compared, or "".
func unproven(j job) string {
	switch {
	case j.head.Err != "":
		return "this tree: " + j.head.Err + "\n" + indent(j.head.Output)
	case j.base.Err != "":
		return "base: " + j.base.Err + "\n" + indent(j.base.Output)
	case !j.head.Ran && !j.base.Ran:
		return "neither side ran the line\n" + indent(j.head.Output)
	}
	return ""
}

func tail(s string) string {
	if len(s) > 2000 {
		return "…" + s[len(s)-2000:]
	}
	return s
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n    ")
}

// remove deletes a folder probecheck made, directories a line locked included.
func remove(dir string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			os.Chmod(p, 0o700)
		}
		return nil
	})
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, "probecheck:", err)
	}
}
