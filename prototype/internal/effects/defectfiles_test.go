package effects

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// defectsDir holds one file per defect, so a fix adds its own file and edits no
// list shared with another fix (#539). Defects 8 to 91 are named by their
// number (NNN-short-name.md). Every later one is named by its issue
// (iNNN-short-name.md, titled "# Defect #NNN: ..."), because a "next free
// number" picked by two branches at once merges without a text conflict and
// then collides.
const defectsDir = "../../../docs/defects"

var (
	defectFileName = regexp.MustCompile(`^(\d{3})-[a-z0-9]+(-[a-z0-9]+)*\.md$`)
	defectTitle    = regexp.MustCompile(`^# Defects? (\d+(?: to \d+)?(?: and \d+(?: to \d+)?)*): \S`)
	issueFileName  = regexp.MustCompile(`^i(\d+)-[a-z0-9]+(-[a-z0-9]+)*\.md$`)
	issueTitle     = regexp.MustCompile(`^# Defect #(\d+): \S`)
)

// TestDefectFiles checks the layout the defect log depends on: a name that
// carries the number or the issue, a title that agrees with the name, an
// overview, a details section, and an ID (a number, a range, or an issue) that
// no other file claims.
func TestDefectFiles(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(defectsDir, "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no defect files under %s (%v)", defectsDir, err)
	}
	var datas []string
	var names []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
			continue
		}
		names = append(names, filepath.Base(f))
		datas = append(datas, string(data))
	}
	for _, p := range checkDefectFiles(names, datas) {
		t.Error(p)
	}
}

// checkDefectFiles returns one problem per fault in the named files, whose
// contents are given in the same order.
// lastNumberedDefect is the highest defect number a file may carry. Later
// defects are named by their issue, which is unique, so two fixes in parallel
// never pick the same number.
const lastNumberedDefect = 91

func checkDefectFiles(names, datas []string) []string {
	var problems []string
	bad := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	claimed := map[string]string{}
	claim := func(id, name string) {
		if other, dup := claimed[id]; dup {
			bad("defect %s is claimed by both %s and %s: a defect has one file, and a numbered one is never reused", id, other, name)
		}
		claimed[id] = name
	}
	for i, name := range names {
		data := datas[i]
		lines := strings.Split(data, "\n")
		var ids []string
		if m := defectFileName.FindStringSubmatch(name); m != nil {
			first, _ := strconv.Atoi(m[1])
			tm := defectTitle.FindStringSubmatch(lines[0])
			if tm == nil {
				bad("%s: first line must be \"# Defect N: title\" or \"# Defects N to M: title\"", name)
				continue
			}
			numbers, ok := defectNumbers(tm[1])
			if !ok || numbers[0] != first {
				bad("%s: title says defect %q, which must start at the number in the name (%d), with each range rising", name, tm[1], first)
				continue
			}
			for _, n := range numbers {
				if n < 1 || n > lastNumberedDefect {
					bad("%s: defect %d is outside 1 to %d; a new defect is named by its issue (iNNN-short-name.md)", name, n, lastNumberedDefect)
				}
				ids = append(ids, strconv.Itoa(n))
			}
		} else if m := issueFileName.FindStringSubmatch(name); m != nil {
			tm := issueTitle.FindStringSubmatch(lines[0])
			if tm == nil || tm[1] != m[1] {
				bad("%s: first line must be \"# Defect #%s: title\", the issue in the name", name, m[1])
				continue
			}
			ids = append(ids, "#"+m[1])
		} else {
			bad("%s: name must be NNN-short-name.md (defects 8 to 91) or iNNN-short-name.md (the defect's issue), lower-case words", name)
			continue
		}
		for _, section := range []string{"## Overview", "## Details"} {
			if !strings.Contains("\n"+data, "\n"+section+"\n") {
				bad("%s: no %q section", name, section)
			}
		}
		for _, id := range ids {
			claim(id, name)
		}
	}
	return problems
}

// defectNumbers expands "16 to 18 and 20 to 25" into the numbers it names, in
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

// TestCheckDefectFiles feeds checkDefectFiles good and bad layouts, including
// the case that motivated naming by issue: two branches each adding a file
// that merges cleanly.
func TestCheckDefectFiles(t *testing.T) {
	body := "\n## Overview\n\nx\n\n## Details\n\nx\n"
	ok := func(title string) string { return title + "\n" + body }
	cases := []struct {
		name  string
		names []string
		datas []string
		want  int // number of problems
	}{
		{"numbered and issue files together", []string{"008-a.md", "i480-b.md", "i481-c.md"},
			[]string{ok("# Defect 8: a"), ok("# Defect #480: b"), ok("# Defect #481: c")}, 0},
		{"two branches adding issue files merge cleanly", []string{"i480-x.md", "i481-y.md"},
			[]string{ok("# Defect #480: x"), ok("# Defect #481: y")}, 0},
		{"one issue in two files", []string{"i480-x.md", "i480-y.md"},
			[]string{ok("# Defect #480: x"), ok("# Defect #480: y")}, 1},
		{"a number claimed by two files", []string{"091-x.md", "091-y.md"},
			[]string{ok("# Defect 91: x"), ok("# Defect 91: y")}, 1},
		{"a range that covers another file's number", []string{"016-a.md", "025-b.md"},
			[]string{ok("# Defects 16 to 25: a"), ok("# Defect 25: b")}, 1},
		{"no details section", []string{"i480-x.md"}, []string{"# Defect #480: x\n\n## Overview\n\nx\n"}, 1},
		{"no overview section", []string{"i480-x.md"}, []string{"# Defect #480: x\n\n## Details\n\nx\n"}, 1},
		{"issue in the title differs from the name", []string{"i480-x.md"}, []string{ok("# Defect #481: x")}, 1},
		{"number in the title differs from the name", []string{"009-x.md"}, []string{ok("# Defect 10: x")}, 1},
		{"a name of neither form", []string{"next-defect.md"}, []string{ok("# Defect 5: x")}, 1},
		{"a number past 91 is refused", []string{"092-x.md"}, []string{ok("# Defect 92: x")}, 1},
		{"a range running past 91 is refused", []string{"090-x.md"}, []string{ok("# Defects 90 to 92: x")}, 1},
		{"number 91 is the last allowed", []string{"091-x.md"}, []string{ok("# Defect 91: x")}, 0},
		{"an issue name with a number title", []string{"i480-x.md"}, []string{ok("# Defect 480: x")}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := checkDefectFiles(c.names, c.datas); len(got) != c.want {
				t.Errorf("want %d problems, got %d: %v", c.want, len(got), got)
			}
		})
	}
}
