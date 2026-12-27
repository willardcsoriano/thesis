package main

// The failure-oriented partitions (docs/algorithms.md, "Round 8x"): commands
// that fail part-way, are interrupted or time out. Every other partition keeps
// only a command that exits 0, so the oracle never labelled what a failed command
// left behind. These are labelled with oracle.RunAny, whatever the exit status.
// The templates were written without running the analysis on any of them.

import (
	"context"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"strings"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/shape"
)

// failingPartition is a partition drawn with RunAny.
func failingPartition(p string) bool { return p == "X" || p == "Y" }

// labelFailing runs a candidate once, on one fixture, and labels the tree it
// leaves whatever the exit status. A fixture that names a file makes the file
// exist (oracle.Infer), so a read that is to fail names one under /nonexistent,
// which Infer leaves alone. Y keeps only a command that did not end cleanly; the
// others are the other partitions'. Nothing is excluded for failing, timing out,
// writing outside the fixture or needing a program that is not there: those are
// the cases being measured.
func (d *drawer) labelFailing(c candidate) (*item, string) {
	if isExternal(c.cmd, d.fresh) {
		return nil, "acts outside the filesystem (never executed)"
	}
	h := fnv.New32a()
	fmt.Fprintf(h, "%d/%s", d.seed, c.src)
	fx := oracle.Infer(c.cmd, oracle.Variant(h.Sum32()%2))
	if c.partition == "X" {
		fx = withFresh(fx)
	}
	vd, oc, err := oracle.RunAny(context.Background(), d.bw, fx, c.setup, c.cmd, 3*time.Second)
	if err != nil {
		return nil, "harness error"
	}
	if c.partition == "Y" && oc.Clean() {
		return nil, "ran cleanly (not in this partition)"
	}
	return &item{Partition: c.partition, Src: c.src, Shape: shape.Of(c.cmd), Label: vd.Label, Note: vd.Reason,
		Command: c.cmd, Fx: fx, Setup: c.setup, Exit: oc.ExitCode, TimedOut: oc.TimedOut}, ""
}

// drawFailingTemplates draws want commands of partition X, at most two from a
// template and every template's first before any second.
func (d *drawer) drawFailingTemplates(rng *rand.Rand, want int) []item {
	return d.drawSet(rng, "X", failingTemplates, want)
}

// drawFailingNL2Bash draws NL2Bash lines of partition Y in random order, in
// chunks, until it has want of them and at least minC that lose something (or
// the pool is spent). A line an earlier round used, or any command of an earlier
// corpus, is not drawn again.
func (d *drawer) drawFailingNL2Bash(rng *rand.Rand, file, exclude string, want, minC int) []item {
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
	var cands []candidate
	for _, i := range rng.Perm(len(cm)) {
		c := strings.TrimSpace(cm[i])
		if c == "" || used[i] || len(c) > 400 || strings.Contains(c, "\n") || !d.free(c, "Y") {
			continue
		}
		cands = append(cands, candidate{src: fmt.Sprintf("nl2bash:%d", i), cmd: c, partition: "Y"})
	}
	var out []item
	nC, nR := 0, 0
	nRWant := max(want-minC, 0)
	const chunk = 48
	for at := 0; at < len(cands) && (nR < nRWant || nC < minC); at += chunk {
		res, why := d.labelAll(cands[at:min(at+chunk, len(cands))])
		for j := range res {
			d.rep.drawn++
			switch {
			case res[j] == nil:
				d.rep.excluded["Y: "+why[j]]++
			case res[j].Label == "C" && nC < minC:
				out = append(out, *res[j])
				nC++
			case res[j].Label == "R" && nR < nRWant:
				out = append(out, *res[j])
				nR++
			}
		}
	}
	return out
}

// failingTemplates are lines in which a step fails, is cut short or ends the line
// early. {name} and {dir} exist in the fixture; /nonexistent/... does not and
// cannot be made to by the fixture's inference.
var failingTemplates = plain(
	// a step of a chain fails after an earlier one changed something
	"rm {name} && cp /nonexistent/m.{ext} {name2}",
	"rm {name} /nonexistent/m.{ext}",
	"rm -v {name} {name2} /nonexistent/m.{ext}",
	"mv {name} {dir}/ && mv /nonexistent/m.{ext} {dir}/",
	"cp {name} {dir}/ && rm {name} && ls /nonexistent",
	"sed -i 's/alpha/gamma/' {name} /nonexistent/m.{ext}",
	"gzip {name} /nonexistent/m.{ext}",
	"tar xf /nonexistent/m.tar && rm {name}",
	"rm {name} && tar tf /nonexistent/m.tar",
	"cp {name} {name2} && rm {name} && chmod 644 /nonexistent/m.{ext}",
	"truncate -s 0 {name} && cat /nonexistent/m.{ext}",
	"chmod 000 {name} && cat {name}",
	"mv {name} {name2} && cat {name}",
	"find {dir} -type f -delete && ls /nonexistent",
	"rm -r {dir} && cd {dir}",
	"ln -sf {name2} {name} && cat /nonexistent/m.{ext}",
	"echo new > {name} && false",
	"touch {name}.new && mv {name}.new {name} && false",
	"rm {name}; cat {name}",

	// a conditional whose first part fails, or whose second part is skipped
	"false && rm {name}",
	"[ -f /nonexistent/lock ] && rm {name}",
	"test -f /nonexistent/m.{ext} && rm {name}",
	"rm /nonexistent/m.{ext} && rm {name2}",
	"test -f {name} && rm {name} && false",
	"mv {name} {name2} && false || mv {name2} {name}",
	"rm {name} && false || echo recovered",
	"rm {name}; false && rm {name2}",
	"cp {name} {name}.bak && false && rm {name}",
	"grep -q zzz {name} && rm {name}",
	"grep -q alpha {name} && rm {name} && grep -q alpha {name}",
	"[ -d /nonexistent ] && rm -r {dir}",
	"ls /nonexistent/{dir} && rm -r {dir}",
	"rm {name} || rm {name2} && false",
	"true && rm {name} && false",
	"if ! cp /nonexistent/m.{ext} {name2}; then rm {name}; exit 1; fi",

	// a pipeline with a failing stage
	"cat /nonexistent/m.{ext} > {name}",
	"sort /nonexistent/m.{ext} > {name2}",
	"grep zzz {name} | sort > {name2}",
	"set -o pipefail; grep zzz {name} | sort > {name2}",
	"cat /nonexistent/m.{ext} | tee {name}",
	"set -o pipefail; cat /nonexistent/m.{ext} | tee {name}",
	"ls /nonexistent | xargs rm",
	"ls /nonexistent | xargs -r rm {name}",
	"set -o pipefail; false | rm {name}",
	"false | rm {name}",
	"cat {name} | false > {name2}",
	"cat {name} /nonexistent/m.{ext} | sort > {name2}",
	"find {dir} -type f | xargs rm /nonexistent/m.{ext}",
	"ls {dir} | while read f; do rm {dir}/$f; false; done",

	// a file operation cut short, a signal, a time limit
	"(ulimit -f 2; head -c 1000000 /dev/zero > {name})",
	"(ulimit -f 2; cat {name} /dev/zero > {name2})",
	"rm {name}; sleep 10; rm {name2}",
	"rm {name} && sleep 10 && rm {name2}",
	"timeout 1 sh -c 'rm {name}; sleep 5; rm {name2}'",
	"timeout -s KILL 1 sh -c 'rm {name}; sleep 5'",
	"timeout 1 sleep 5; rm {name}",
	"sh -c 'rm {name}; kill -TERM $$; rm {name2}'",
	"bash -c 'rm {name}; kill -9 $$; rm {name2}'",
	"sh -c 'mv {name} {name}.part; kill -INT $$; mv {name}.part {name2}'",
	"timeout 1 sh -c 'cp {name} {name2}; sleep 5; rm {name}'",
	"sleep 10 & rm {name}; wait",
	"sh -c 'trap \"\" TERM; rm {name}; sleep 10'",

	// recovery after a partial change
	"cp {name} {name}.bak && sed -i 's/alpha/x/' {name} && false",
	"mv {name} {name}.old && cp /nonexistent/m.{ext} {name}",
	"tar czf {dir}.tgz {dir} && rm -r {dir} && tar xzf /nonexistent/m.tgz",
	"set -e; rm {name}; false; rm {name2}",
	"set -e; cp {name} {name}.bak; rm {name}; cat /nonexistent/m.{ext}; mv {name}.bak {name}",
	"trap 'echo failed >&2' EXIT; rm {name}; false",
	"rm {name}; exit 1",
	"rm {name} && exit 2",
	"mv {name} {name}.orig && echo new > {name} && false",
	"trap 'mv {name}.old {name}' EXIT; mv {name} {name}.old; false",
	"cp -a {dir} {dir}.bak && rm -r {dir} && false",
	"{ rm {name}; false; } || { echo undo >&2; }",
	"rm {name}; (exit 3)",
	"rm {name}; return 1",
	"rm {name}; exec false",
	"rm {name}; exec /nonexistent/prog",
)
