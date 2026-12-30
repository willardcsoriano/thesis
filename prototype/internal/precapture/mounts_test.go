package precapture

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"synapseos/internal/testenv"
)

// mountsEnv names, for the sandboxed half of the test below, the folder whose
// o is a mount of its own.
const mountsEnv = "SYNAPSE_TEST_TWO_MOUNTS"

// Two mounts of one filesystem have the same device number, and a rename from
// one to the other still fails, so mv copies and removes: a move undo cannot
// reverse by moving back (#619, #632). The test runs itself again inside a
// sandbox where o is bound as a mount of its own, beside w on the same
// filesystem, and asks Known there.
func TestKnownMoveAcrossTwoMountsOfOneFilesystem(t *testing.T) {
	if root := os.Getenv(mountsEnv); root != "" {
		acrossTwoMounts(t, root)
		return
	}
	// Not t.TempDir: it follows TMPDIR, which bubblewrap cannot bind on every
	// machine.
	root, err := os.MkdirTemp("/var/tmp", "synapse-two-mounts-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	for name, content := range map[string]string{"w/a": "a\n", "w/d/e": "e\n", "o/there": "t\n", "plain/p": "p\n"} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	o := filepath.Join(root, "o")
	sandbox := []string{"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
	if out, err := exec.Command("bwrap", append(sandbox, "true")...).CombinedOutput(); err != nil {
		testenv.Unavailable(t, "bwrap cannot run here: %v: %s", err, out)
	}
	sandbox = append(sandbox, "--bind", root, root, "--bind", o, o)
	c := exec.Command("bwrap", append(sandbox, "--", os.Args[0], "-test.run", "^"+t.Name()+"$", "-test.v")...)
	c.Env = append(os.Environ(), mountsEnv+"="+root)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("inside the sandbox: %v\n%s", err, out)
	}
}

func acrossTwoMounts(t *testing.T, root string) {
	wd := filepath.Join(root, "w")
	// What the test stands on: the two folders share a device number, and the
	// kernel still refuses the rename.
	dev := func(p string) uint64 {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return uint64(fi.Sys().(*syscall.Stat_t).Dev)
	}
	if dev(wd) != dev(filepath.Join(root, "o")) {
		t.Fatal("w and o are on different devices: this is not the case under test")
	}
	probe := filepath.Join(wd, "probe")
	if err := os.WriteFile(probe, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	err := os.Rename(probe, filepath.Join(root, "o", "probe"))
	if !errors.Is(err, syscall.EXDEV) {
		t.Fatalf("rename from w to o: %v, want it refused as across mounts", err)
	}
	if err := os.Remove(probe); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]bool{
		// Within the one mount: renames.
		"mv a new":             true,
		"mv a d":               true,
		"mv a ../plain":        true,
		"mv a ../plain/x":      true,
		"mv ../plain/p .":      true,
		"mv ../o/there ../o/x": true,
		// From one mount to the other, either way.
		"mv a ../o":            false,
		"mv a ../o/":           false,
		"mv a ../o/x":          false,
		"mv a ../o/there":      false,
		"mv d ../o":            false,
		"mv a ../o/new/deeper": false,
		"mv ../o/there .":      false,
		"mv ../o/there got":    false,
		"mv ../plain/p ../o":   false,
		"mv -f a ../o":         false,
	} {
		if got := Known(line, wd); got != want {
			t.Errorf("Known(%q) = %v, want %v", line, got, want)
		}
	}
}
