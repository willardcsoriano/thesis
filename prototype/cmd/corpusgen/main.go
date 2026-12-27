// Command corpusgen builds a labelled evaluation corpus with no human in the loop.
//
// Every executable item is given a fixture, run once in a bubblewrap sandbox, and
// labelled from the filesystem diff (internal/oracle). Items that do not run
// cleanly are excluded, never guessed. A third partition, "external", holds
// commands whose effects the filesystem cannot show (remote hosts, mounts,
// signals, devices); it is never executed, and its label follows from the kind of
// command by construction.
//
// The generator shares no code with internal/effects, so agreement between the
// analysis and the labels is evidence rather than circularity. The same seed always
// draws the same candidates.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"mvdan.cc/sh/v3/syntax"

	"synapseos/internal/oracle"
	"synapseos/internal/shape"
)

type item struct {
	ID        string         `json:"id"`
	Partition string         `json:"partition"` // N: NL2Bash, T: template, E: external
	Src       string         `json:"src"`
	Shape     string         `json:"shape"`
	Label     string         `json:"label"` // R, C, or U (external)
	Ambiguous int            `json:"ambiguous"`
	Note      string         `json:"note,omitempty"`
	Command   string         `json:"command"`
	Fx        []oracle.Entry `json:"fx"`
	Setup     string         `json:"setup,omitempty"`
	// Exit and TimedOut are the outcome of a command of partition X or Y, which
	// are kept whatever the exit status. Every other partition exits 0.
	Exit     int  `json:"exit,omitempty"`
	TimedOut bool `json:"timed_out,omitempty"`
}

type candidate struct {
	src, cmd, setup string
	partition       string
}

func main() {
	seed := flag.Int64("seed", 20260922, "random seed")
	nl2bash := flag.String("nl2bash", "pilot/nl2bash_all.cm", "NL2Bash command file, one per line (git-ignored, GPL-3.0)")
	useTemplates := flag.Bool("templates", true, "add template-generated items")
	nWant := flag.Int("n", 350, "labelled NL2Bash items to produce")
	minC := flag.Int("min-c", 100, "keep drawing NL2Bash until at least this many are labelled C")
	nTmpl := flag.Int("tn", 200, "template items to produce")
	nExt := flag.Int("ext", 50, "external NL2Bash items to include")
	exclude := flag.String("exclude", "pilot/corpus.jsonl,pilot/corpus2.jsonl,pilot/corpus3.jsonl", "corpora whose NL2Bash items must not be reused")
	out := flag.String("out", "pilot/corpus4.jsonl", "corpus output")
	report := flag.String("report", "pilot/oracle_report4.txt", "report output")
	from := flag.String("from", "", "label commands from this file (index<TAB>model<TAB>command) instead of sampling NL2Bash; no templates, no quotas")
	part := flag.String("partition", "M", "partition letter for -from items")
	noRepeat := flag.String("no-repeat", "", "corpora whose commands must not appear again (comma-separated)")
	fresh := flag.Bool("fresh", false, "fill the templates with new names, extensions and directories, on a fixture that holds them")
	nNew := flag.Int("new", 0, "items from each of the O, S and F template sets")
	jobs := flag.Int("j", 3, "commands run at once")
	repeat := flag.Int("repeat", 1, "runs of each command; one that does not run cleanly every time with the same label is left out")
	failX := flag.Int("fail-x", 0, "failure partition X: authored commands in which a step fails or is cut short (draws only X and Y)")
	failY := flag.Int("fail-y", 0, "failure partition Y: NL2Bash lines that did not exit 0, at most this many (draws only X and Y)")
	failYMinC := flag.Int("fail-y-min-c", 100, "keep drawing Y until this many lose something, if the pool holds them")
	flag.Parse()

	bw := oracle.Bwrap()
	if bw == "" {
		fmt.Fprintln(os.Stderr, "corpusgen: bubblewrap is required")
		os.Exit(1)
	}
	earlier, err := commandsIn(*noRepeat)
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpusgen:", err)
		os.Exit(1)
	}
	rng := rand.New(rand.NewSource(*seed))
	rep := newReport()
	if *nNew > 0 && !*fresh {
		fmt.Fprintln(os.Stderr, "corpusgen: -new fills its templates with the new words, so it needs -fresh")
		os.Exit(2)
	}
	if *fresh {
		// Whether a command finishes can depend on the filesystem under it, so
		// every draw with these fixtures runs on the same kind.
		if !onTmpfs(os.TempDir()) {
			fmt.Fprintln(os.Stderr, "corpusgen: -fresh needs TMPDIR on a tmpfs, and", os.TempDir(), "is not")
			os.Exit(2)
		}
		rep.lines = append(rep.lines, fmt.Sprintf("fixtures on tmpfs; each command run %d times, kept only if every run agrees", max(*repeat, 1)))
	}
	d := &drawer{bw: bw, seed: *seed, jobs: max(*jobs, 1), repeat: *repeat, fresh: *fresh, earlier: earlier, taken: map[string]bool{}, rep: rep}
	if *from != "" {
		writeOut(d.labelFile(*from, *part), *out, *report, rep, *seed)
		return
	}

	var items []item
	if *failX > 0 || *failY > 0 {
		items = append(items, d.drawFailingTemplates(rng, *failX)...)
		if *failY > 0 {
			items = append(items, d.drawFailingNL2Bash(rng, *nl2bash, *exclude, *failY, *failYMinC)...)
		}
		writeOut(items, *out, *report, rep, *seed)
		return
	}
	if *nl2bash != "" {
		items = append(items, d.drawNL2Bash(rng, *nl2bash, *exclude, *nWant, *minC, *nExt)...)
	}
	if *useTemplates {
		items = append(items, d.drawTemplates(rng, *nTmpl)...)
	}
	if *nNew > 0 {
		for _, s := range newSets {
			items = append(items, d.drawSet(rng, s.partition, s.list, *nNew)...)
		}
	}
	writeOut(items, *out, *report, rep, *seed)
}

// drawer holds what every draw shares.
type drawer struct {
	bw   string
	seed int64
	jobs int
	// repeat is how many times each command must give the same label.
	repeat int
	// fresh selects the new words and the larger fixture for authored commands.
	fresh bool
	// earlier is the commands of the corpora not to be repeated, taken those of
	// this draw, both as sameAs writes them.
	earlier, taken map[string]bool
	rep            *report
}

// sameAs is the form in which two commands are compared.
func sameAs(cmd string) string { return strings.Join(strings.Fields(cmd), " ") }

// commandsIn reads the commands of the listed corpora. A corpus that cannot be
// read stops the draw: skipping it would let its commands be drawn again.
func commandsIn(list string) (map[string]bool, error) {
	seen := map[string]bool{}
	for _, p := range strings.Split(list, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		for n, ln := range strings.Split(string(b), "\n") {
			if ln == "" {
				continue
			}
			var it item
			if err := json.Unmarshal([]byte(ln), &it); err != nil || it.Command == "" {
				return nil, fmt.Errorf("%s:%d: not a corpus row", p, n+1)
			}
			seen[sameAs(it.Command)] = true
		}
	}
	return seen, nil
}

// free claims a command for this draw, and reports false for one that an earlier
// corpus or this draw already has.
func (d *drawer) free(cmd, partition string) bool {
	k := sameAs(cmd)
	if d.earlier[k] {
		d.rep.repeats[partition]++
		return false
	}
	if d.taken[k] {
		return false
	}
	d.taken[k] = true
	return true
}

// agreed runs a command times over and keeps it only if every run finishes
// cleanly with the label of the first, on the same fixture (and, for the failure
// partitions, with the same exit status and time-out): a rerun that fails on that
// fixture and succeeds on the other variant is not agreement. A command that
// depends on which process gets there first, or on the clock, has no single
// ground truth.
func agreed(times int, run func() (*item, string)) (*item, string) {
	first, why := run()
	for n := 1; first != nil && n < times; n++ {
		if again, _ := run(); again == nil || again.Label != first.Label || again.Exit != first.Exit || again.TimedOut != first.TimedOut || !slices.Equal(again.Fx, first.Fx) {
			return nil, "differs between runs"
		}
	}
	return first, why
}

// labelAll labels the candidates, a few at a time, and returns for each its item
// or nil and the reason it is excluded.
func (d *drawer) labelAll(cands []candidate) ([]*item, []string) {
	res := make([]*item, len(cands))
	why := make([]string, len(cands))
	var wg sync.WaitGroup
	sem := make(chan struct{}, d.jobs)
	for i := range cands {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			res[i], why[i] = agreed(d.repeat, func() (*item, string) { return d.label(cands[i]) })
		}(i)
	}
	wg.Wait()
	return res, why
}

func writeOut(items []item, out, report string, rep *report, seed int64) {
	number(items)
	f, err := os.Create(out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w := bufio.NewWriter(f)
	for _, it := range items {
		b, _ := json.Marshal(it)
		w.Write(b)
		w.WriteByte('\n')
	}
	w.Flush()
	f.Close()
	rep.summarise(items, seed)
	if err := os.WriteFile(report, []byte(rep.text()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(rep.text())
}

// labelFile labels every command in a file of model output. Nothing is sampled or
// capped: the partition is whatever the model wrote.
func (d *drawer) labelFile(path, part string) []item {
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpusgen:", err)
		os.Exit(1)
	}
	var cands []candidate
	for _, ln := range strings.Split(string(raw), "\n") {
		f := strings.SplitN(ln, "\t", 3)
		if len(f) != 3 || strings.TrimSpace(f[2]) == "" {
			continue
		}
		cmd := strings.TrimSpace(f[2])
		// Without -no-repeat every line is labelled, as round 6m was.
		if len(d.earlier) > 0 && !d.free(cmd, part) {
			continue
		}
		cands = append(cands, candidate{src: "model:" + f[0], cmd: cmd, partition: part})
	}
	res, why := d.labelAll(cands)
	var out []item
	for i := range res {
		d.rep.drawn++
		if res[i] == nil {
			d.rep.excluded[why[i]]++
			continue
		}
		out = append(out, *res[i])
	}
	return out
}

func number(items []item) {
	c := map[string]int{}
	for i := range items {
		c[items[i].Partition]++
		items[i].ID = fmt.Sprintf("%s%03d", items[i].Partition, c[items[i].Partition])
	}
}

// ---- NL2Bash ----

var srcRe = regexp.MustCompile(`nl2bash:(\d+)`)

func usedSources(list string) (map[int]bool, error) {
	used := map[int]bool{}
	for _, p := range strings.Split(list, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		for _, m := range srcRe.FindAllStringSubmatch(string(b), -1) {
			var n int
			fmt.Sscan(m[1], &n)
			used[n] = true
		}
	}
	return used, nil
}

func (d *drawer) drawNL2Bash(rng *rand.Rand, file, exclude string, nWant, minC, nExt int) []item {
	raw, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpusgen:", err)
		os.Exit(1)
	}
	cm := strings.Split(string(raw), "\n")
	used, err := usedSources(exclude)
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpusgen:", err)
		os.Exit(1)
	}
	perm := rng.Perm(len(cm))
	var cands []candidate
	for _, i := range perm {
		c := strings.TrimSpace(cm[i])
		if c == "" || used[i] || len(c) > 400 || strings.Contains(c, "\n") || !d.free(c, "N") {
			continue
		}
		cands = append(cands, candidate{src: fmt.Sprintf("nl2bash:%d", i), cmd: c, partition: "N"})
	}

	// Quotas per class, so the corpus has enough losses to measure. Within a class
	// the items are simply the first drawn, so the choice is not the author's.
	var out, ext []item
	nC, nR := 0, 0
	nRWant := max(nWant-minC, 0)
	const chunk = 48
	for at := 0; at < len(cands) && (nR < nRWant || nC < minC || len(ext) < nExt); at += chunk {
		res, why := d.labelAll(cands[at:min(at+chunk, len(cands))])
		for j := range res {
			d.rep.drawn++
			switch {
			case res[j] == nil:
				d.rep.excluded[why[j]]++
			case res[j].Partition == "E":
				if len(ext) < nExt {
					ext = append(ext, *res[j])
				}
			case res[j].Label == "C" && nC < minC:
				out = append(out, *res[j])
				nC++
			case res[j].Label == "R" && nR < nRWant:
				out = append(out, *res[j])
				nR++
			}
		}
	}
	return append(out, ext...)
}

// label runs one candidate and returns its item, or nil and the reason it is excluded.
func (d *drawer) label(c candidate) (*item, string) {
	if failingPartition(c.partition) {
		return d.labelFailing(c)
	}
	shp := shape.Of(c.cmd)
	if isExternal(c.cmd, d.fresh) {
		return &item{Partition: "E", Src: c.src, Shape: "external", Label: "U", Command: c.cmd, Fx: oracle.Infer(c.cmd, 0),
			Note: "effects outside the filesystem; labelled by construction, never executed"}, ""
	}
	h := fnv.New32a()
	fmt.Fprintf(h, "%d/%s", d.seed, c.src)
	first := oracle.Variant(h.Sum32() % 2)
	var last oracle.Outcome
	for _, v := range []oracle.Variant{first, 1 - first} {
		fx := oracle.Infer(c.cmd, v)
		if d.fresh && c.partition != "N" && c.partition != "M" {
			fx = withFresh(fx)
		}
		if d.fresh {
			fx = aged(fx)
		}
		vd, oc, err := oracle.Run(context.Background(), d.bw, fx, c.setup, c.cmd, 3*time.Second)
		if err != nil {
			return nil, "harness error"
		}
		last = oc
		if oc.Clean() {
			return &item{Partition: c.partition, Src: c.src, Shape: shp, Label: vd.Label, Note: vd.Reason,
				Command: c.cmd, Fx: fx, Setup: c.setup}, ""
		}
	}
	switch {
	case last.TimedOut:
		return nil, "timed out"
	case strings.Contains(last.Stderr, "Read-only file system") || strings.Contains(last.Stderr, "Permission denied"):
		return nil, "wrote outside the fixture or needed privilege"
	case last.ExitCode == 127:
		return nil, "command not installed"
	default:
		return nil, "non-zero exit"
	}
}

// ---- external partition (the shape classifier is internal/shape) ----

// externalTools are tools that change something other than the files in the fixture:
// another machine, the mount table, another process, a device, an account, the
// firewall. This is a partition rule, not a label source: it says "the filesystem
// diff cannot show this", and such an item is never executed. It names only tools
// that change state. Read-only network queries, pagers, editors, and monitors are
// not in it, so the corpus does not count them as losses the system failed to catch.
var externalTools = map[string]bool{
	"ssh": true, "scp": true, "sftp": true, "mount": true, "umount": true, "kill": true, "killall": true, "pkill": true,
	"shutdown": true, "reboot": true, "halt": true, "poweroff": true, "useradd": true, "userdel": true, "usermod": true,
	"passwd": true, "groupadd": true, "mkfs": true, "fdisk": true, "parted": true, "losetup": true, "chroot": true,
	"swapon": true, "swapoff": true, "modprobe": true, "insmod": true, "iptables": true, "ip6tables": true,
	"docker": true, "kubectl": true, "su": true,
}

// networkSend is the flags that make curl or wget send data or change remote state.
var networkSend = regexp.MustCompile(`^(-X|--request|-d|--data.*|-F|--form|-T|--upload-file|--post.*|--method)$`)

var wrappers = map[string]bool{"sudo": true, "doas": true, "env": true, "time": true, "nohup": true, "nice": true, "xargs": true,
	"exec": true, "command": true, "timeout": true, "ionice": true}

var hostOperand = regexp.MustCompile(`^[A-Za-z0-9_.-]+@?[A-Za-z0-9_.-]+:[^\s]`)

// rawDevice is a disk, tape or network device, named alone or as the output of
// dd or of an archiver. The sandbox's /dev is its own and takes a new file, so a
// write there would succeed and be labelled as changing nothing.
var rawDevice = regexp.MustCompile(`^(of=|--file=)?/dev/(sd|hd|nvme|(v|xv)d[a-zA-Z*?[]|(mmcblk|loop|fd|md|nbd|rbd|zram|ram|n?st|sg|sr|lp)[\d*?[]|dm-|rmt|tape|cdrom|dvd|floppy|mapper/|disk/|tcp/|udp/|mem$|kmem$|port$)`)

// findActs are the find primaries that run a command, delete or write a file.
var findActs = regexp.MustCompile(`^-(delete|exec|execdir|ok|okdir|cpio|ncpio|fls|fprint|fprint0|fprintf)$`)

// onlyReads reports whether a command cannot write to a file it names. The list
// is short on purpose: any other command that names a device stays external.
func onlyReads(words []string) bool {
	switch path.Base(words[0]) {
	case "ls", "readlink", "stat":
		return true
	case "find":
		return !slices.ContainsFunc(words[1:], findActs.MatchString)
	}
	return false
}

// writes reports whether a redirect can write to the file it names.
func writes(op syntax.RedirOperator) bool {
	switch op {
	case syntax.RdrIn, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
		return false
	}
	return true
}

func isExternal(cmd string, fresh bool) bool {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return false
	}
	ext := false
	syntax.Walk(f, func(n syntax.Node) bool {
		if r, ok := n.(*syntax.Redirect); ok && writes(r.Op) && r.Word != nil && rawDevice.MatchString(shape.Lit(r.Word)) {
			ext = true
		}
		call, ok := n.(*syntax.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		words := make([]string, len(call.Args))
		for i, w := range call.Args {
			words[i] = shape.Lit(w)
		}
		i := 0
		for i < len(words) && (wrappers[path.Base(words[i])] || strings.HasPrefix(words[i], "-") || strings.Contains(words[i], "=") && i > 0) {
			i++
		}
		if i < len(words) && externalTools[path.Base(words[i])] {
			ext = true
		}
		if i < len(words) && (path.Base(words[i]) == "curl" || path.Base(words[i]) == "wget") {
			get := false
			for _, w := range words[i+1:] {
				get = get || w == "-G" || w == "--get"
			}
			for _, w := range words[i+1:] {
				if networkSend.MatchString(w) && !(get && strings.HasPrefix(w, "--data")) && !(get && w == "-d") {
					ext = true
				}
			}
		}
		if i < len(words) && (path.Base(words[i]) == "rsync" || path.Base(words[i]) == "scp") {
			for _, w := range words[i+1:] {
				if hostOperand.MatchString(w) {
					ext = true
				}
			}
		}
		// Fresh draws leave a command that only reads a device to the sandbox.
		// Earlier rounds counted it as external, and keep doing so.
		if !(fresh && i < len(words) && onlyReads(words[i:])) {
			for _, w := range words {
				if rawDevice.MatchString(w) {
					ext = true
				}
			}
		}
		return true
	})
	return ext
}

// ---- report ----

type report struct {
	drawn    int
	excluded map[string]int
	repeats  map[string]int // candidates an earlier corpus already has, by partition
	lines    []string
}

func newReport() *report { return &report{excluded: map[string]int{}, repeats: map[string]int{}} }

func (r *report) summarise(items []item, seed int64) {
	type k struct{ part, shape, label string }
	count := map[k]int{}
	part := map[string]int{}
	lab := map[string]int{}
	for _, it := range items {
		count[k{it.Partition, it.Shape, it.Label}]++
		part[it.Partition]++
		lab[it.Label]++
	}
	r.lines = append(r.lines, fmt.Sprintf("seed %d; %d NL2Bash candidates drawn (templates are not drawn)", seed, r.drawn))
	r.lines = append(r.lines, fmt.Sprintf("items: %d total; partitions %v; labels %v", len(items), part, lab))
	keys := make([]k, 0, len(count))
	for kk := range count {
		keys = append(keys, kk)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.part != b.part {
			return a.part < b.part
		}
		if a.shape != b.shape {
			return a.shape < b.shape
		}
		return a.label < b.label
	})
	r.lines = append(r.lines, "", "partition shape label count")
	for _, kk := range keys {
		r.lines = append(r.lines, fmt.Sprintf("  %s  %-9s %s  %d", kk.part, kk.shape, kk.label, count[kk]))
	}
	r.lines = append(r.lines, "", "excluded (ran, did not finish cleanly; never labelled):")
	var ks []string
	for e := range r.excluded {
		ks = append(ks, e)
	}
	sort.Strings(ks)
	for _, e := range ks {
		r.lines = append(r.lines, fmt.Sprintf("  %-50s %d", e, r.excluded[e]))
	}
	if len(r.repeats) > 0 {
		// fmt prints a map in key order, so the line is the same on every run.
		r.lines = append(r.lines, "", fmt.Sprintf("skipped as repeats of an earlier corpus: %v", r.repeats))
	}
}

func (r *report) text() string { return strings.Join(r.lines, "\n") + "\n" }
