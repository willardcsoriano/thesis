package claudecode

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/testenv"
)

// freezeSource is a small stand-in for an install folder: two "versions" of
// a CLI side by side, as the native installer leaves them, and a directory
// that cannot be written, as a package manager may leave one.
func freezeSource(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	for name, body := range map[string]string{"1.0.0": "old", "1.0.1": "new"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ro := filepath.Join(src, "locked")
	if err := os.Mkdir(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ro, "f"), []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })
	return src
}

// freezeCache points the operator's cache at a fresh folder and returns the
// folder the copies go in.
func freezeCache(t *testing.T) string {
	t.Helper()
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	base := filepath.Join(cache, "agentprobe")
	// A copy keeps its source's read-only directories, which the test
	// folder's own removal cannot empty. This runs after the helpers are
	// killed and before that removal.
	t.Cleanup(func() { removeTree(base) })
	return base
}

// copies lists the copy directories in base.
func copies(t *testing.T, base string) []string {
	t.Helper()
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), frozenPrefix) {
			out = append(out, filepath.Join(base, e.Name()))
		}
	}
	return out
}

// TestHelperFreezer is the run the freeze tests start and kill: it freezes
// the folder it is given, prints where the copy is, and waits to be killed.
// It does nothing in a normal test run.
func TestHelperFreezer(t *testing.T) {
	src := os.Getenv("AGENTPROBE_TEST_FREEZE")
	if src == "" {
		t.Skip("helper process only")
	}
	dst, _, err := Freeze(src, os.Getenv("AGENTPROBE_TEST_FREEZE_ONLY"), nil)
	if err != nil {
		os.Stdout.WriteString("error " + err.Error() + "\n")
		os.Exit(1)
	}
	os.Stdout.WriteString("frozen " + dst + "\n")
	time.Sleep(5 * time.Minute)
	os.Exit(1) // the test that started it has gone without killing it
}

// startFreezer starts a run that freezes src and stays alive. It returns the
// copy's directory and the process, which the test kills.
func startFreezer(t *testing.T, src string) (string, *exec.Cmd) {
	t.Helper()
	dir, cmd, err := tryFreezer(t, src)
	if err != nil {
		t.Fatal(err)
	}
	return dir, cmd
}

// tryFreezer is startFreezer for a goroutine, which may not end the test.
func tryFreezer(t *testing.T, src string) (string, *exec.Cmd, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperFreezer$", "-test.count=1")
	cmd.Env = append(os.Environ(), "AGENTPROBE_TEST_FREEZE="+src)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", nil, err
	}
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if dst, ok := strings.CutPrefix(sc.Text(), "frozen "); ok {
			return filepath.Dir(dst), cmd, nil
		}
		if strings.HasPrefix(sc.Text(), "error ") {
			return "", nil, fmt.Errorf("the helper could not freeze: %s", sc.Text())
		}
	}
	return "", nil, fmt.Errorf("the helper ended without freezing: %s", errOut.String())
}

// kill ends a helper the way a killed run ends: at once, with no cleanup.
func kill(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
}

// TestFreezeRemovesAKilledRunsCopyAndLeavesALiveOnes: a run killed after its
// freeze leaves its copy behind; the next start removes it, read-only
// directories and all, and does not touch the copy of a run that is alive.
func TestFreezeRemovesAKilledRunsCopyAndLeavesALiveOnes(t *testing.T) {
	base := freezeCache(t)
	src := freezeSource(t)
	dead, deadRun := startFreezer(t, src)
	live, _ := startFreezer(t, src)
	kill(t, deadRun)
	if _, err := os.Stat(filepath.Join(dead, "pkg", "locked", "f")); err != nil {
		t.Fatalf("the killed run left no copy to remove, so the test shows nothing: %v", err)
	}

	var notes bytes.Buffer
	dst, done, err := Freeze(src, "", &notes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dead); !os.IsNotExist(err) {
		t.Errorf("the killed run's copy is still there: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(live, "pkg", "1.0.1")); err != nil || string(b) != "new" {
		t.Errorf("the live run's copy was touched: %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(live, "pkg", "locked", "f")); err != nil || string(b) != "x" {
		t.Errorf("the live run's copy was touched: %q, %v", b, err)
	}
	if !strings.Contains(notes.String(), "removed the frozen CLI copy a dead run left at "+dead) {
		t.Errorf("the removal was not said: %q", notes.String())
	}
	if strings.Contains(notes.String(), live) {
		t.Errorf("a live run's copy is named: %q", notes.String())
	}
	done()
	if _, err := os.Lstat(filepath.Dir(dst)); !os.IsNotExist(err) {
		t.Errorf("this run's own copy is left after cleanup: %v", err)
	}
	if got := copies(t, base); len(got) != 1 || got[0] != live {
		t.Errorf("copies left = %v, want only the live run's %s", got, live)
	}
}

// TestFreezeRunsAtOnceKeepTheirOwnCopies: several runs start together, each
// sweeping as it starts, and every one still has its whole copy afterwards.
// Then each is killed and one more start leaves nothing behind.
func TestFreezeRunsAtOnceKeepTheirOwnCopies(t *testing.T) {
	base := freezeCache(t)
	src := freezeSource(t)
	const n = 6
	dirs := make([]string, n)
	runs := make([]*exec.Cmd, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dirs[i], runs[i], errs[i] = tryFreezer(t, src)
		}()
	}
	// This process freezes and cleans up in a loop meanwhile, so a sweep
	// and a removal race the helpers' copies while they are being made.
	for range 20 {
		_, done, err := Freeze(src, "1.0.1", nil)
		if err != nil {
			t.Fatal(err)
		}
		done()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for _, d := range dirs {
		if seen[d] {
			t.Fatalf("two runs share the copy %s", d)
		}
		seen[d] = true
		for _, f := range []string{"1.0.0", "1.0.1", "locked/f"} {
			if _, err := os.Stat(filepath.Join(d, "pkg", f)); err != nil {
				t.Errorf("a run's copy lost %s: %v", f, err)
			}
		}
	}
	if got := copies(t, base); len(got) != n {
		t.Errorf("%d copies, want the %d live runs': %v", len(got), n, got)
	}
	for _, r := range runs {
		kill(t, r)
	}
	_, done, err := Freeze(src, "1.0.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	done()
	if got := copies(t, base); len(got) != 0 {
		t.Errorf("copies left after every run was killed: %v", got)
	}
}

// TestFreezeCopiesOneFileWhenAsked: an install that is one executable among
// other versions is frozen as that one file, at the same relative path, and
// nothing else from the folder comes with it.
func TestFreezeCopiesOneFileWhenAsked(t *testing.T) {
	freezeCache(t)
	src := freezeSource(t)
	dst, done, err := Freeze(src, "1.0.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "1.0.1" {
		t.Fatalf("the copy holds %v, want only 1.0.1", entries)
	}
	want, err := os.Stat(filepath.Join(src, "1.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dst, "1.0.1"))
	if err != nil || fi.Mode() != want.Mode() || fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("the copied file's mode = %v, %v; want the source's %v, executable", fi.Mode(), err, want.Mode())
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "1.0.1")); string(b) != "new" {
		t.Errorf("content = %q", b)
	}
}

// TestFreezeRefusesAFileOutsideTheFolder: the one file to copy is named
// relative to the install folder and cannot leave it, even where the file
// it would reach exists: such a name would also put the copy outside its own
// directory.
func TestFreezeRefusesAFileOutsideTheFolder(t *testing.T) {
	base := freezeCache(t)
	parent := t.TempDir()
	src := filepath.Join(parent, "a", "install")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(parent, "a", "beside"), filepath.Join(parent, "above")} {
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	abs := filepath.Join(parent, "above")
	for _, only := range []string{"../beside", "../../above", "x/../../beside", abs, ".."} {
		if _, done, err := Freeze(src, only, nil); err == nil {
			done()
			t.Errorf("only = %q was accepted", only)
		}
	}
	if entries, err := os.ReadDir(base); err == nil {
		for _, e := range entries {
			if e.Name() != makeLock {
				t.Errorf("a refused freeze left %s in the cache folder", e.Name())
			}
		}
	}
}

// TestFreezeFailureLeavesNothing: a copy that cannot be made is removed, and
// its lock is let go, so nothing is left for a later start to find.
func TestFreezeFailureLeavesNothing(t *testing.T) {
	base := freezeCache(t)
	src := freezeSource(t)
	if _, _, err := Freeze(src, "no-such-version", nil); err == nil {
		t.Fatal("a missing file was frozen")
	}
	if _, _, err := Freeze(filepath.Join(src, "missing"), "", nil); err == nil {
		t.Fatal("a missing folder was frozen")
	}
	if got := copies(t, base); len(got) != 0 {
		t.Errorf("a failed freeze left %v", got)
	}
}

// TestSweepLeavesWhatItCannotProveDead: a copy with no owner lock (one made
// before copies had them, or anything else by that name) is left and named,
// and so is everything that is not a copy directory. Nothing outside the
// cache folder is ever removed through a link.
func TestSweepLeavesWhatItCannotProveDead(t *testing.T) {
	base := freezeCache(t)
	src := freezeSource(t)
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	precious := filepath.Join(outside, "precious")
	if err := os.WriteFile(precious, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	// An unlocked lock file outside the cache: were a link to it followed,
	// the copy holding the link would look dead.
	if err := os.WriteFile(filepath.Join(outside, ownerLock), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	old := filepath.Join(base, frozenPrefix+"old") // no lock file at all
	linked := filepath.Join(base, frozenPrefix+"linked")
	lockIsDir := filepath.Join(base, frozenPrefix+"lockdir")
	lockIsLink := filepath.Join(base, frozenPrefix+"locklink")
	for _, d := range []string{old, lockIsDir, lockIsLink} {
		if err := os.MkdirAll(filepath.Join(d, "pkg"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "pkg", "f"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(lockIsDir, ownerLock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, ownerLock), filepath.Join(lockIsLink, ownerLock)); err != nil {
		t.Fatal(err)
	}
	// A link named like a copy, pointing at a folder that holds an
	// unlocked lock file: the sweep must not go through it.
	if err := os.Symlink(outside, linked); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, frozenPrefix+"file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(base, "runs")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, ownerLock), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	var notes bytes.Buffer
	_, done, err := Freeze(src, "1.0.1", &notes)
	if err != nil {
		t.Fatal(err)
	}
	done()
	for _, p := range []string{old, lockIsDir, lockIsLink, linked, file, other, precious,
		filepath.Join(old, "pkg", "f"), filepath.Join(lockIsLink, "pkg", "f"), filepath.Join(outside, ownerLock), filepath.Join(other, ownerLock)} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}
	for _, d := range []string{old, lockIsDir, lockIsLink} {
		if !strings.Contains(notes.String(), "frozen CLI copy "+d+" has no owner lock, so it is left") {
			t.Errorf("%s is left without a word: %q", d, notes.String())
		}
	}
	if strings.Contains(notes.String(), "removed") {
		t.Errorf("something was removed: %q", notes.String())
	}
}

// TestSweepRemovesAnUnlockedCopy: the case the sweep exists for, without a
// second process: a copy whose lock file nothing holds is removed.
func TestSweepRemovesAnUnlockedCopy(t *testing.T) {
	base := freezeCache(t)
	src := freezeSource(t)
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	dead := filepath.Join(base, frozenPrefix+"dead")
	if err := os.MkdirAll(filepath.Join(dead, "pkg", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dead, ownerLock), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dead, "pkg"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dead, "pkg"), 0o755) })
	_, done, err := Freeze(src, "1.0.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if _, err := os.Lstat(dead); !os.IsNotExist(err) {
		t.Errorf("the unlocked copy is still there: %v", err)
	}
}

// TestFreezeHoldsItsLockUntilCleanup: this run's copy is locked for as long
// as it is in use, which is all that keeps another run's sweep off it.
func TestFreezeHoldsItsLockUntilCleanup(t *testing.T) {
	freezeCache(t)
	src := freezeSource(t)
	dst, done, err := Freeze(src, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(filepath.Dir(dst), ownerLock)
	// A second open file description is refused the lock even in the same
	// process, as another run's would be.
	if f, err := lockFile(lock, false, false); err != errLocked {
		if f != nil {
			f.Close()
		}
		t.Fatalf("the copy's lock could be taken while it is in use: %v", err)
	}
	// A sweep by this same process leaves it too.
	sweepFrozen(filepath.Dir(filepath.Dir(dst)), nil)
	if _, err := os.Stat(filepath.Join(dst, "1.0.1")); err != nil {
		t.Fatalf("a sweep removed a copy in use: %v", err)
	}
	done()
	if _, err := os.Lstat(filepath.Dir(dst)); !os.IsNotExist(err) {
		t.Errorf("copy left after cleanup: %v", err)
	}
}

// TestResolveInstallSaysWhenTheCLIIsOneFile: a bare executable on PATH is an
// install of one file, so only it is frozen; a package is frozen whole.
func TestResolveInstallSaysWhenTheCLIIsOneFile(t *testing.T) {
	versions := t.TempDir()
	for _, v := range []string{"2.0.0", "2.0.1"} {
		if err := os.WriteFile(filepath.Join(versions, v), []byte("\x7fELF"+v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	if err := os.Symlink(filepath.Join(versions, "2.0.1"), filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	in, err := ResolveInstall()
	if err != nil {
		t.Fatal(err)
	}
	if !in.Single || in.Only() != "2.0.1" || in.Exe != "2.0.1" {
		t.Errorf("install = %+v, only = %q; want the one file 2.0.1", in, in.Only())
	}

	pkg := t.TempDir()
	if err := os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"@anthropic-ai/claude-code"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "cli"), []byte("\x7fELFx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(pkg, "cli"), filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	in, err = ResolveInstall()
	if err != nil {
		t.Fatal(err)
	}
	if in.Single || in.Only() != "" || in.PackageDir != pkg {
		t.Errorf("install = %+v, only = %q; want the whole package", in, in.Only())
	}
}

// TestRealCLIRunsFromItsFrozenCopy freezes the installed CLI as a batch does
// and starts it from the copy, in the jail with no network. For the native
// install it is the check that the one file is all the CLI needs: the copy
// holds that file and nothing else, at the size of one version.
func TestRealCLIRunsFromItsFrozenCopy(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	freezeCache(t)
	exe, err := os.Stat(filepath.Join(in.PackageDir, in.Exe))
	if err != nil {
		t.Fatal(err)
	}
	frozen, done, err := Freeze(in.PackageDir, in.Only(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	var files int
	var size int64
	if err := filepath.WalkDir(frozen, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		files, size = files+1, size+fi.Size()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("frozen copy: %d file(s), %d MiB; one file install: %v", files, size>>20, in.Single)
	if in.Single && (files != 1 || size != exe.Size()) {
		t.Errorf("the copy of a one-file install holds %d files and %d bytes, want the executable's %d bytes alone", files, size, exe.Size())
	}
	in.PackageDir = frozen
	sb := Sandbox{Bwrap: bw, Prlimit: Prlimit(), Net: Network{Mode: NetHost}, Install: in}
	w, err := NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Remove()
	// Without --share-net the sandbox has a network of its own with
	// nothing in it but loopback.
	argv := slices.DeleteFunc(sb.Argv(w, "", []string{sb.Exe(), "--version"}), func(a string) bool { return a == "--share-net" })
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = sb.Env("")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Claude Code") {
		t.Fatalf("--version from the frozen copy: %v: %s", err, out)
	}
}

// TestFreezeWaitsForAnotherStart: making a copy, sweeping and removing a
// copy are done one process at a time, under one lock beside the copies, so
// a sweep never meets a copy whose lock its maker has not taken yet, nor one
// half removed. While another start holds that lock, a freeze makes nothing
// and a cleanup removes nothing; both go on when it is let go.
func TestFreezeWaitsForAnotherStart(t *testing.T) {
	base := freezeCache(t)
	src := freezeSource(t)
	dst, done, err := Freeze(src, "1.0.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := lockFile(filepath.Join(base, makeLock), true, false)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	froze := make(chan error, 1)
	var second func()
	go func() {
		var err error
		_, second, err = Freeze(src, "1.0.1", nil)
		froze <- err
	}()
	cleaned := make(chan struct{})
	go func() { done(); close(cleaned) }()

	select {
	case err := <-froze:
		t.Fatalf("a freeze went ahead while another start held the lock: %v", err)
	case <-cleaned:
		t.Fatal("a cleanup went ahead while another start held the lock")
	case <-time.After(300 * time.Millisecond):
	}
	if got := copies(t, base); len(got) != 1 || got[0] != filepath.Dir(dst) {
		t.Fatalf("copies while the lock is held = %v, want only the first, untouched", got)
	}
	if _, err := os.Stat(filepath.Join(dst, "1.0.1")); err != nil {
		t.Fatalf("the first copy was touched while the lock was held: %v", err)
	}
	other.Close()
	select {
	case err := <-froze:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the freeze did not go on after the lock was let go")
	}
	select {
	case <-cleaned:
	case <-time.After(10 * time.Second):
		t.Fatal("the cleanup did not go on after the lock was let go")
	}
	second()
	if got := copies(t, base); len(got) != 0 {
		t.Errorf("copies left = %v", got)
	}
}
