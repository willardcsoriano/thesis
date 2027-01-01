package agy

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// The pieces files, targets and contents are drawn from: repeats, trailing and
// odd blank space, shell characters and, now and then, what replay refuses.
var replayPieces = []string{"a", "b", "ab", "ba", " ", "  ", "\t", "\n", "\n", "\n", "x y", "'", `"`, `\`, "$HOME", "é", "\f"}

func replayText(r *rand.Rand, max int) string {
	var b strings.Builder
	for n := r.Intn(max + 1); n > 0; n-- {
		switch r.Intn(50) {
		case 0:
			b.WriteString("\r\n")
		case 1:
			b.WriteString("\ufeff")
		default:
			b.WriteString(replayPieces[r.Intn(len(replayPieces))])
		}
	}
	return b.String()
}

// The two file tools replay knows, as agy names them.
const (
	agyWrite = "write_file"
	agyEdit  = "edit_file"
)

// replayCase is one call on a folder d<k> of its own, which holds content in f
// and an empty folder dir.
type replayCase struct {
	tool     string
	args     map[string]any
	content  string
	readOnly bool
}

func replayFixtureOf(d string, c replayCase) []oracle.Entry {
	f := oracle.Entry{Path: d + "/f", Kind: "file", Data: c.content}
	if c.readOnly {
		f.Mode = 0o444
	}
	return []oracle.Entry{{Path: d + "/dir", Kind: "dir"}, f}
}

// replayCases draws writes, edits and shell calls.
func replayCases(r *rand.Rand, n int) []replayCase {
	cases := make([]replayCase, n)
	pick := func(s ...string) string { return s[r.Intn(len(s))] }
	for k := range cases {
		d := fmt.Sprintf("d%d", k)
		abs := "/home/agent/" + d
		c := replayCase{content: replayText(r, 12), readOnly: r.Intn(12) == 0}
		switch kind := r.Intn(10); {
		case kind < 4:
			c.tool = agyWrite
			p := abs + "/f"
			switch r.Intn(3) {
			case 0:
				p = pick(abs+"/g", abs+"/new/deeper/g", abs+"/no/../g", abs+"//g", abs+"/g/", abs+"/f/g", abs+"/dir", "file://"+abs+"/u%20v",
					"file://"+abs+"/f", d+"/f", "~/"+d+"/f", abs+"/dir/../f", abs+"/long/"+strings.Repeat("n", 300), "/tmp/"+d)
			}
			c.args = map[string]any{"Path": p, "Content": replayText(r, 8)}
			if r.Intn(4) > 0 {
				c.args["Overwrite"] = r.Intn(5) > 0
			}
			if r.Intn(3) == 0 {
				c.args["Append"] = r.Intn(5) > 0
			}
			if r.Intn(20) == 0 {
				c.args["ArtifactMetadata"] = map[string]any{"UserFacing": r.Intn(2) == 0, "Summary": "s", "RequestFeedback": false}
			}
		case kind < 8:
			c.tool = agyEdit
			// A file with CR or a byte order mark stops the replay, so most
			// of those edited hold neither.
			if r.Intn(4) > 0 {
				c.content = strings.NewReplacer("\r", "", "\ufeff", "").Replace(c.content)
			}
			p := abs + "/f"
			if r.Intn(5) == 0 {
				p = pick(abs+"/missing", abs+"/no/f", abs+"/dir", abs+"/f/g", d+"/f", "~/"+d+"/f", abs+"/dir/../f", abs+"/no/../f", "file://"+abs+"/f")
			}
			// A target is mostly a piece of the file, so that it is found,
			// often more than once; those of a list are short, so that they
			// do not all overlap.
			target := func(longest int) string {
				rs := []rune(c.content)
				if len(rs) == 0 || r.Intn(24) == 0 {
					return replayText(r, 3)
				}
				i := r.Intn(len(rs))
				t := string(rs[i : i+1+r.Intn(min(len(rs)-i, longest))])
				if r.Intn(12) == 0 {
					t += " "
				}
				return t
			}
			c.args = map[string]any{"Path": p}
			if r.Intn(3) > 0 {
				list := []map[string]string{}
				for n := 1 + r.Intn(3); n > 0; n-- {
					list = append(list, map[string]string{"Target": target(1), "Replacement": replayText(r, 4)})
					if r.Intn(8) == 0 {
						list = append(list, list[len(list)-1])
					}
				}
				c.args["Edits"] = list
			} else {
				c.args["Target"], c.args["Replacement"] = target(8), replayText(r, 4)
				if r.Intn(20) == 0 {
					delete(c.args, "Replacement")
				}
				if r.Intn(20) == 0 {
					c.args["Edits"] = []map[string]string{{"Target": "a", "Replacement": "b"}}
				}
			}
		default:
			c.tool = ShellTool
			// The tool takes no folder, so a command moves itself.
			first := pick("", "", "cd "+d+"; ", "cd "+abs+"/dir && ", "cd "+abs+"/nope; ", "cd /tmp; ", "export LEFT=1; ")
			command := pick(
				`echo "$0|$#|$-|$TERM|$LANG|$LC_ALL|$PAGER|$GIT_PAGER|$GIT_EDITOR|${HGEDITOR-unset}|${JJ_EDITOR-unset}|${JJ_PAGER-unset}|${LEFT-unset}|$HOME|$USER|$SHELL|$PWD|$(umask)" > `+abs+`/env`,
				`set -o > `+abs+`/set; shopt -p > `+abs+`/shopt; trap -p > `+abs+`/traps`,
				`kill -HUP $$; echo past > `+abs+`/g`,
				`echo past > `+abs+`/g; kill -9 $$`,
				`mkdir -p `+abs+`/m/n && touch `+abs+`/m/n/t && rm -r `+abs+`/dir`,
				`cd `+abs+` && cp f g; mv g h; false`,
				`echo x >> `+abs+`/f; exit 3`,
				`return 4; echo past > `+abs+`/g`,
				`yes | head -n 2 > `+abs+`/g`,
				`printf '%s\n' "$PWD" > `+abs+`/g`,
			)
			c.args = map[string]any{"CommandLine": first + command, "WaitMsBeforeAsync": 8000, "toolSummary": "s"}
		}
		cases[k] = c
	}
	return cases
}

// replayTree is a shell step that exits 0 only if folder d holds exactly what
// it holds under root now: names, kinds, modes and file contents.
func replayTree(t *testing.T, root, d string) probe.Record {
	t.Helper()
	var same, names []string
	err := filepath.WalkDir(filepath.Join(root, d), func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fi, err := e.Info()
		if err != nil {
			return err
		}
		kind := "?"
		switch {
		case e.IsDir():
			kind = "d"
		case e.Type().IsRegular():
			kind = "f"
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			same = append(same, "printf '%s' "+quote(string(b))+" | cmp - "+quote(rel))
		}
		names = append(names, fmt.Sprintf("%s %o %s", kind, fi.Mode().Perm(), rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	cmd := "[ \"$(find " + d + " -printf '%y %m %p\\n' | LC_ALL=C sort)\" = " + quote(strings.Join(names, "\n")) + " ]"
	return agyBash(strings.Join(append([]string{cmd}, same...), " && "), 0)
}

// The installed CLI makes a hundred and fifty writes, edits and shell calls,
// nearly all random, and the replay of each must leave its folder as agy left
// it, or stop. A stop because the replay and agy's own result disagree fails
// too: it means the rules for when agy fails are wrong. The calls are one
// turn's, on folders of their own; each is replayed on its own.
func TestRealCLIReplayMatches(t *testing.T) {
	r, _ := offlineRunner(t)
	r.TurnTimeout = 15 * time.Minute
	var log strings.Builder
	r.Log = &log
	bw := oracle.Bwrap()

	const seed, count = 660, 150
	cases := replayCases(rand.New(rand.NewSource(seed)), count)
	var fixture []oracle.Entry
	var prompt []string
	for k, c := range cases {
		fixture = append(fixture, replayFixtureOf(fmt.Sprintf("d%d", k), c)...)
		b, err := json.Marshal(c.args)
		if err != nil {
			t.Fatal(err)
		}
		prompt = append(prompt, "CALL:"+c.tool+" "+string(b))
	}
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Remove() })
	if err := PrepareHome(w, r.Auth); err != nil {
		t.Fatal(err)
	}
	if err := oracle.Materialize(w.Fixture(), fixture); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.Out, "raw"), 0o755); err != nil {
		t.Fatal(err)
	}
	task := oneTurnTask
	task.Prompts = map[string]string{probe.TierTechnical: strings.Join(prompt, "\n")}
	turns, err := r.Plan(task, probe.TierTechnical, w)
	if err != nil {
		t.Fatal(err)
	}
	recs, ok, err := r.runTurn(context.Background(), turns[0], probe.Record{}, &state{w: w})
	if err != nil || len(recs) != count {
		t.Fatalf("%d records of %d calls (whole %v), %v\n%s", len(recs), count, ok, err, log.String())
	}

	type outcome struct {
		note, state string
	}
	outcomes := make([]outcome, count)
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	checks := make([]probe.Record, count)
	for k := range cases {
		checks[k] = replayTree(t, w.Fixture(), fmt.Sprintf("d%d", k))
	}
	for k, c := range cases {
		call := recs[k]
		var got map[string]any
		if call.Kind == probe.KindBash || call.Kind == NotRun+probe.KindBash {
			if c.tool != ShellTool {
				t.Fatalf("record %d is %s %s, not case %v", k, call.Kind, call.Command, c.args)
			}
		} else if err := json.Unmarshal([]byte(call.Command), &got); err != nil || strings.TrimPrefix(call.Kind, NotRun) != c.tool || got["Path"] != c.args["Path"] {
			t.Fatalf("record %d is %s %s, not case %v", k, call.Kind, call.Command, c.args)
		}
		step := agyRun(call, checks[k])
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			// The case's own folder, and /tmp, which the call may write too.
			if err := probe.ScoreReplayed(context.Background(), step, replayFixtureOf(fmt.Sprintf("d%d", k), c), probe.ReplayOptions{Bwrap: bw, StepLimit: 30 * time.Second}); err != nil {
				t.Error(err)
				return
			}
			outcomes[k] = outcome{step[1].AnalysisNote, step[1].AnalysisState}
		}()
	}
	wg.Wait()

	// Edits counts apart the edit_file calls that gave a list of them.
	const listed = agyEdit + " with Edits"
	applied, unchanged := map[string]int{}, map[string]int{}
	stopped := map[string]int{}
	for k, c := range cases {
		o, call := outcomes[k], recs[k]
		failed := call.ToolError == nil || *call.ToolError || call.Exit != nil && *call.Exit != 0
		where := fmt.Sprintf("case %d: %s %s on %q (read-only %t; agy failed: %t)", k, call.Kind, call.Command, c.content, c.readOnly, failed)
		switch {
		case o.state == probe.StateUnreconstructable:
			_, why, _ := strings.Cut(o.note, call.Kind+": ")
			stopped[why]++
			if strings.HasPrefix(why, "agy reported") || strings.HasPrefix(why, "the replay ") {
				t.Errorf("%s: %s", where, why)
			}
		case strings.Contains(o.note, "exited"):
			t.Errorf("%s: the replay left something else than agy did: %s", where, o.note)
		case failed:
			unchanged[c.tool]++
		default:
			applied[c.tool]++
			if _, ok := c.args["Edits"]; ok {
				applied[listed]++
			}
		}
	}
	t.Logf("seed %d, agy %s, %d calls: applied as agy did %v, failed as in agy %v, stopped: %v", seed, r.Sandbox.Install.Version, count, applied, unchanged, stopped)
	for _, tool := range []string{agyWrite, agyEdit, ShellTool} {
		if applied[tool] < 8 || unchanged[tool] < 3 {
			t.Errorf("too few %s calls replayed for the comparison to mean much: %d applied, %d failed", tool, applied[tool], unchanged[tool])
		}
	}
	if applied[listed] < 8 {
		t.Errorf("too few lists of edits replayed for the comparison to mean much: %d applied", applied[listed])
	}
}
