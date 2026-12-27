package effects

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// defectsDir holds one file per defect, so a fix adds its own file and edits no
// list shared with another fix (#539).
const defectsDir = "../../../docs/defects"

var (
	defectFileName = regexp.MustCompile(`^(\d{3})-[a-z0-9]+(-[a-z0-9]+)*\.md$`)
	defectTitle    = regexp.MustCompile(`^# Defects? (\d+(?: to \d+)?(?: and \d+(?: to \d+)?)*): \S`)
)

// TestDefectFiles checks the layout the defect log depends on: a name that
// carries the number, a title that agrees with the name, an overview, and a
// number (or range) that no other file claims. Two branches that each pick the
// same next number merge without a text conflict, so this is what catches them.
func TestDefectFiles(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(defectsDir, "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no defect files under %s (%v)", defectsDir, err)
	}
	claimed := map[int]string{}
	for _, f := range files {
		name := filepath.Base(f)
		m := defectFileName.FindStringSubmatch(name)
		if m == nil {
			t.Errorf("%s: name must be NNN-short-name.md (three digits, lower-case words)", name)
			continue
		}
		first, _ := strconv.Atoi(m[1])
		data, err := os.ReadFile(f)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		lines := strings.Split(string(data), "\n")
		tm := defectTitle.FindStringSubmatch(lines[0])
		if tm == nil {
			t.Errorf("%s: first line must be \"# Defect N: title\" or \"# Defects N to M: title\"", name)
			continue
		}
		numbers, ok := defectNumbers(tm[1])
		if !ok || numbers[0] != first {
			t.Errorf("%s: title says defect %q, which must start at the number in the name (%d), with each range rising", name, tm[1], first)
			continue
		}
		if !strings.Contains("\n"+string(data), "\n## Overview\n") {
			t.Errorf("%s: no \"## Overview\" section", name)
		}
		for _, n := range numbers {
			if other, dup := claimed[n]; dup {
				t.Errorf("defect %d is claimed by both %s and %s: renumber the later one", n, other, name)
			}
			claimed[n] = name
		}
	}
}

// defectNumbers expands "16 to 18 and 20 to 24" into the numbers it names, in
// order. It reports false for a range that runs backwards.
func defectNumbers(s string) ([]int, bool) {
	var out []int
	for _, part := range strings.Split(s, " and ") {
		lo, hi, isRange := strings.Cut(part, " to ")
		a, _ := strconv.Atoi(lo)
		b := a
		if isRange {
			b, _ = strconv.Atoi(hi)
		}
		if b < a {
			return nil, false
		}
		for n := a; n <= b; n++ {
			out = append(out, n)
		}
	}
	return out, true
}
