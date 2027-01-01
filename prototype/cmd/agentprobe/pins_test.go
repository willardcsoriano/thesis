package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"synapseos/internal/probe/agy"
)

var pinLine = regexp.MustCompile(`^([a-z]+)\t([0-9]+\.[0-9]+\.[0-9]+)\t(native|npm (@[a-z0-9-]+/)?[a-z0-9-]+)(\t[0-9a-f]{64}\t[0-9a-f]{64})?$`)

// The setup script reads this output, so its shape is fixed here, and every
// driver of the batch has a line.
func TestPinsShapeAndCoverage(t *testing.T) {
	var out, errOut strings.Builder
	if code := run(context.Background(), []string{"pins"}, func(string) string { return "" }, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.HasSuffix(out.String(), "\n") {
		t.Fatalf("the last line has no newline: %q", out.String())
	}
	seen, sums := map[string]string{}, map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") {
		m := pinLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("not name, version, how and any two sha256, tab-separated: %q", line)
		}
		if _, dup := seen[m[1]]; dup {
			t.Fatalf("%s is listed twice", m[1])
		}
		seen[m[1]], sums[m[1]] = m[3], m[5]
	}
	// setup.sh refuses to install agy without both checksums.
	if want := "\t" + agy.ArchiveSHA256 + "\t" + agy.ProgramSHA256; sums["agy"] != want {
		t.Errorf("agy's line ends %q, want %q", sums["agy"], want)
	}
	// A driver is a package under internal/probe that has a NOTES.md; a new
	// one has to be listed here, as a pin or as left out of the batch.
	drivers := map[string]string{"claudecode": "claude", "codex": "codex", "agy": "agy", "pi": "pi"}
	notes, err := filepath.Glob(filepath.Join("..", "..", "internal", "probe", "*", "NOTES.md"))
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, n := range notes {
		dir := filepath.Base(filepath.Dir(n))
		name, known := drivers[dir]
		if !known {
			t.Errorf("driver %s has no pin and is not listed as left out", dir)
			continue
		}
		found++
		if _, ok := seen[name]; name != "" && !ok {
			t.Errorf("driver %s: no line for %s", dir, name)
		}
	}
	if found != len(drivers) {
		t.Errorf("found %d of the %d driver folders", found, len(drivers))
	}
	if seen["node"] != "native" {
		t.Errorf("node is installed from its own release, got %q", seen["node"])
	}
}

// Each pinned version and checksum is one the driver's notes name, so a
// constant cannot move without its notes.
func TestPinsMatchTheNotes(t *testing.T) {
	dirs := map[string]string{"claude": "claudecode", "codex": "codex", "agy": "agy", "pi": "pi"}
	for _, p := range pins {
		dir, ok := dirs[p.name]
		if !ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join("..", "..", "internal", "probe", dir, "NOTES.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{p.version, p.archive, p.program} {
			if !strings.Contains(string(b), value) {
				t.Errorf("%s: NOTES.md never names %s", p.name, value)
			}
		}
	}
}

func TestPinsTakesNoArgument(t *testing.T) {
	var out, errOut strings.Builder
	if code := run(context.Background(), []string{"pins", "claude"}, func(string) string { return "" }, &out, &errOut); code != 2 || out.Len() != 0 {
		t.Fatalf("exit %d, stdout %q", code, out.String())
	}
}
