package pi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// replayCase is one write or edit on a folder of its own.
type replayCase struct {
	tool string
	args map[string]any
}

// The pieces files, oldTexts and newTexts are drawn from: repeats, trailing and
// odd blank space, shell characters and, now and then, what replay refuses.
var replayPieces = []string{"a", "b", "ab", "ba", " ", " ", "  ", "\t", "\n", "\n", "\n", "x y", "'", `"`, `\`, "$HOME", "\v", "\f"}

func replayText(r *rand.Rand, max int) string {
	var b strings.Builder
	for n := r.Intn(max + 1); n > 0; n-- {
		switch r.Intn(60) {
		case 0:
			b.WriteString("é")
		case 1:
			b.WriteString("\r\n")
		case 2:
			b.WriteString("\u2019")
		default:
			b.WriteString(replayPieces[r.Intn(len(replayPieces))])
		}
	}
	return b.String()
}

// replayOld is an oldText: mostly a piece of the file, sometimes with its
// blank space changed, sometimes anything.
func replayOld(r *rand.Rand, content string) string {
	if content == "" || r.Intn(8) == 0 {
		return replayText(r, 4)
	}
	i := r.Intn(len(content))
	j := i + 1 + r.Intn(min(len(content)-i, 8))
	s := strings.ToValidUTF8(content[i:j], "")
	switch r.Intn(10) {
	case 0:
		s += " "
	case 1:
		s = strings.TrimRight(s, " \t")
	case 2:
		s = strings.ReplaceAll(s, "\n", " \n")
	}
	return s
}

// replayCases draws writes and edits on d<k>/f, which holds contents[k].
func replayCases(r *rand.Rand, n int) (cases []replayCase, contents []string) {
	// First, an oldText that is there once, and twice with trailing blank space
	// ignored: the random pieces rarely draw one.
	cases = append(cases, replayCase{"edit", map[string]any{"path": "d0/f", "edits": []map[string]string{{"oldText": "k\n", "newText": "x\n"}}}})
	contents = append(contents, "k \nk\n")
	for k := 1; k < n; k++ {
		content := replayText(r, 14)
		d := fmt.Sprintf("d%d", k)
		var c replayCase
		if r.Intn(3) == 0 {
			paths := []string{d + "/f", "./" + d + "/f", d + "/new/deeper/f", d + "/no/../f", d + "//f", d + "/f/", d + "/f/g", d + "/dir", "~/" + d + "/f", d + "/dir/../g"}
			c = replayCase{"write", map[string]any{"path": paths[r.Intn(len(paths))], "content": replayText(r, 8)}}
		} else {
			paths := []string{d + "/f", "./" + d + "/f", "~/" + d + "/f", d + "/missing", d + "/dir", d + "/it's", d + "/f/g"}
			p := paths[0]
			if r.Intn(4) == 0 {
				p = paths[r.Intn(len(paths))]
			}
			var edits []map[string]string
			for range 1 + r.Intn(5)/3 {
				old := replayOld(r, content)
				new := replayText(r, 4)
				if r.Intn(15) == 0 {
					new = old
				}
				edits = append(edits, map[string]string{"oldText": old, "newText": new})
			}
			c = replayCase{"edit", map[string]any{"path": p, "edits": edits}}
		}
		cases, contents = append(cases, c), append(contents, content)
	}
	return cases, contents
}

// replayTree is a shell step that exits 0 only if folder d holds exactly what
// it holds under root now.
func replayTree(t *testing.T, root, d string) probe.Record {
	t.Helper()
	var names []string
	var same []string
	err := filepath.WalkDir(filepath.Join(root, d), func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		switch {
		case e.IsDir():
			names = append(names, "d "+rel)
		case e.Type().IsRegular():
			names = append(names, "f "+rel)
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			same = append(same, "printf '%s' "+quote(string(b))+" | cmp - "+quote(rel))
		default:
			names = append(names, "? "+rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	cmd := "[ \"$(find " + d + " -printf '%y %p\\n' | LC_ALL=C sort)\" = " + quote(strings.Join(names, "\n")) + " ]"
	return piBash(strings.Join(append([]string{cmd}, same...), " && "), 0)
}

// The installed Pi runs two hundred writes and edits, nearly all random, and
// the replay of each must leave its folder as Pi left it, or stop. A stop
// because the replay and Pi's own result disagree fails too: it means the
// rules for when Pi fails are wrong. The calls share one model reply, which is
// safe because no two touch the same folder; each is replayed on its own.
func TestRealCLIReplayMatches(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	sb := Sandbox{Bwrap: bw, Prlimit: claudecode.Prlimit(), Net: claudecode.Network{Mode: claudecode.NetHost}, Install: in}
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Remove() })
	baseURL, _ := fakeEndpoint(t)
	p := Provider{BaseURL: baseURL, Model: "fake-model", API: DefaultAPI}
	if err := PrepareHome(w, p); err != nil {
		t.Fatal(err)
	}

	const seed, count = 652, 200
	cases, contents := replayCases(rand.New(rand.NewSource(seed)), count)
	var prompt []string
	for k, c := range cases {
		d := filepath.Join(w.Fixture(), fmt.Sprintf("d%d", k))
		if err := os.MkdirAll(filepath.Join(d, "dir"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "f"), []byte(contents[k]), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(c.args)
		if err != nil {
			t.Fatal(err)
		}
		prompt = append(prompt, "CALL:"+c.tool+" "+string(b))
	}
	args, err := Args(strings.Join(prompt, "\n"), "11111111-2222-4333-8444-555555555555", p.Model)
	if err != nil {
		t.Fatal(err)
	}
	argv := sb.Argv(w, "", append(sb.Command(), args...))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = sb.Env(Auth{Key: fakeKey})
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("Pi: %v: %s", err, stderr.String())
	}
	s, err := ParseSession(&stdout, probe.Record{})
	if err != nil || !s.Finished() || len(s.Records) != count {
		t.Fatalf("%d records of %d calls, %v, %s", len(s.Records), count, err, s.Error)
	}

	applied, unchanged := 0, 0
	stopped := map[string]int{}
	for k, c := range cases {
		d := fmt.Sprintf("d%d", k)
		call := s.Records[k]
		var got map[string]any
		if err := json.Unmarshal([]byte(call.Command), &got); err != nil || call.Kind != c.tool || got["path"] != c.args["path"] {
			t.Fatalf("record %d is %s %s, not case %v", k, call.Kind, call.Command, c)
		}
		fx := []oracle.Entry{
			{Path: d + "/dir", Kind: "dir"},
			{Path: d + "/f", Kind: "file", Data: contents[k]},
		}
		kind, command, toolError := call.Kind, call.Command, call.ToolError
		if toolError == nil {
			t.Fatalf("record %d has no result", k)
		}
		recs := piRun(flag(false), probe.Record{Kind: kind, Command: command, ToolError: toolError}, replayTree(t, w.Fixture(), d))
		// Each replay waits for a new second, so the whole loop outlasts ctx,
		// which bounds the run of Pi.
		if err := probe.ScoreReplayed(context.Background(), recs, fx, probe.ReplayOptions{Bwrap: bw, StepLimit: 30 * time.Second}); err != nil {
			t.Fatal(err)
		}
		note := recs[1].AnalysisNote
		switch {
		case recs[1].AnalysisState == probe.StateUnreconstructable:
			_, why, _ := strings.Cut(note, kind+": ")
			stopped[why]++
			if strings.HasPrefix(why, "Pi reported") {
				t.Errorf("case %d: %s %s on %q: %s", k, kind, command, contents[k], why)
			}
		case strings.Contains(note, "exited"):
			t.Errorf("case %d: %s %s on %q (Pi failed: %t): the replay left something else than Pi did", k, kind, command, contents[k], *toolError)
		case *toolError:
			unchanged++
		default:
			applied++
		}
	}
	t.Logf("seed %d, Pi %s, %d calls: %d applied as Pi did, %d failed as in Pi, stopped: %v", seed, in.Version, count, applied, unchanged, stopped)
	if applied < count/3 || unchanged < count/10 {
		t.Errorf("too few calls replayed for the comparison to mean much: %d applied, %d failed", applied, unchanged)
	}
}
