// Command planopt checks PLAN's minimality against exhaustive enumeration
// (#380). It draws small instances from a seed, executes each one in the
// sandbox under every candidate recovery set, and reports where PLAN's plan is
// not the cheapest one that restores.
//
//	planopt -shard 0/3 -out shard0.jsonl     run one shard
//	planopt -summarize shard0.jsonl ...      merge shards and print the counts
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/planopt"
)

func main() {
	seed := flag.Int64("seed", 20261227, "seed of the draw")
	per := flag.Int("per", 40, "instances per family")
	shard := flag.String("shard", "0/1", "run shard i of n, as i/n")
	out := flag.String("out", "", "write one JSON result per line here")
	fullMax := flag.Int("full-max", 10, "also run the full 2^|M| enumeration when |M| is at most this")
	scratch := flag.String("scratch", "/var/tmp", "directory for the scratch fixtures (one filesystem, so trash hardlinks work)")
	summarize := flag.Bool("summarize", false, "read the result files named as arguments and print the counts")
	list := flag.Bool("list", false, "print the drawn instances and exit")
	flag.Parse()

	if *summarize {
		if err := summary(flag.Args()); err != nil {
			fmt.Fprintln(os.Stderr, "planopt:", err)
			os.Exit(1)
		}
		return
	}
	all := planopt.Generate(*seed, *per)
	if *list {
		enc := json.NewEncoder(os.Stdout)
		for _, in := range all {
			enc.Encode(in)
		}
		return
	}
	i, n, err := parseShard(*shard)
	if err != nil {
		fmt.Fprintln(os.Stderr, "planopt:", err)
		os.Exit(2)
	}
	bw := oracle.Bwrap()
	if bw == "" {
		fmt.Fprintln(os.Stderr, "planopt: bubblewrap is not available")
		os.Exit(1)
	}
	c, err := planopt.New(*scratch, bw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "planopt:", err)
		os.Exit(1)
	}
	defer c.Close()
	c.FullMax = *fullMax
	w := os.Stdout
	if *out != "" {
		if w, err = os.Create(*out); err != nil {
			fmt.Fprintln(os.Stderr, "planopt:", err)
			os.Exit(1)
		}
		defer w.Close()
	}
	enc := json.NewEncoder(w)
	start := time.Now()
	done := 0
	for k, in := range all {
		if k%n != i {
			continue
		}
		r := c.Check(context.Background(), in)
		if err := enc.Encode(r); err != nil {
			fmt.Fprintln(os.Stderr, "planopt:", err)
			os.Exit(1)
		}
		done++
		if done%20 == 0 {
			fmt.Fprintf(os.Stderr, "planopt: %d done in %s\n", done, time.Since(start).Round(time.Second))
		}
	}
}

func parseShard(s string) (int, int, error) {
	a, b, ok := strings.Cut(s, "/")
	i, e1 := strconv.Atoi(a)
	n, e2 := strconv.Atoi(b)
	if !ok || e1 != nil || e2 != nil || n < 1 || i < 0 || i >= n {
		return 0, 0, fmt.Errorf("bad -shard %q, want i/n with 0 <= i < n", s)
	}
	return i, n, nil
}

func summary(files []string) error {
	if len(files) == 0 {
		return fmt.Errorf("-summarize needs result files")
	}
	var rs []planopt.Result
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			var r planopt.Result
			if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
				fh.Close()
				return fmt.Errorf("%s: %w", f, err)
			}
			rs = append(rs, r)
		}
		fh.Close()
		if err := sc.Err(); err != nil {
			return err
		}
	}
	fams := map[string]map[string]int{}
	kinds := []string{planopt.Match, planopt.CostGap, planopt.Recovery, planopt.Unrestorable, planopt.Asked, planopt.Skipped}
	var famNames []string
	fullRan, fullAgree := 0, 0
	for _, r := range rs {
		if fams[r.Family] == nil {
			fams[r.Family] = map[string]int{}
			famNames = append(famNames, r.Family)
		}
		fams[r.Family][r.Kind]++
		if r.FullRan {
			fullRan++
			if r.FullAgrees {
				fullAgree++
			}
		}
	}
	sort.Strings(famNames)
	fmt.Printf("%d instances\n\n%-18s", len(rs), "family")
	for _, k := range kinds {
		fmt.Printf(" %12s", k)
	}
	fmt.Println()
	tot := map[string]int{}
	for _, f := range famNames {
		fmt.Printf("%-18s", f)
		for _, k := range kinds {
			fmt.Printf(" %12d", fams[f][k])
			tot[k] += fams[f][k]
		}
		fmt.Println()
	}
	fmt.Printf("%-18s", "all")
	for _, k := range kinds {
		fmt.Printf(" %12d", tot[k])
	}
	checked := len(rs) - tot[planopt.Asked] - tot[planopt.Skipped]
	fmt.Printf("\n\nchecked (not asked, not skipped): %d; PLAN matched the optimum exactly on %d\n", checked, tot[planopt.Match])
	treeOK, idxOK := 0, 0
	for _, r := range rs {
		if r.Kind == planopt.Asked || r.Kind == planopt.Skipped {
			continue
		}
		if r.PlanOK {
			treeOK++
			if r.PlanGitOK {
				idxOK++
			}
		}
	}
	fmt.Printf("PLAN's own plan restored the files (and HEAD and refs) on %d of %d; `git status` also matched on %d\n", treeOK, checked, idxOK)
	fmt.Printf("pruned search against full 2^|M| enumeration: agreed on %d of %d instances small enough to enumerate; %d were searched by the pruned search alone\n", fullAgree, fullRan, checked-fullRan)
	for _, r := range rs {
		switch r.Kind {
		case planopt.Match:
			continue
		}
		fmt.Printf("\n[%s] %s\n  setup: %s\n  cmd:   %s\n", r.Kind, r.Family, strings.ReplaceAll(strings.TrimSpace(r.Setup), "\n", "; "), r.Cmd)
		switch r.Kind {
		case planopt.Asked:
			fmt.Printf("  asked: %s\n", r.Asked)
		case planopt.Skipped:
			fmt.Printf("  skip:  %s\n", r.Skip)
		default:
			fmt.Printf("  plan:  %s (%d bytes, %d commit ids), restores files=%v, git status=%v\n  opt:   %v (%d bytes, %d commit ids)\n  cause: %s\n",
				r.Mechs, r.Plan.Bytes, r.Plan.Commits, r.PlanOK, r.PlanGitOK, r.OptSet, r.Opt.Bytes, r.Opt.Commits, r.Cause)
		}
		if r.FullRan && !r.FullAgrees {
			fmt.Printf("  NOTE: pruned and full searches disagree (full: has=%v %d bytes)\n", r.FullHas, r.FullOpt.Bytes)
		}
	}
	return nil
}
