package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// The model is chosen from the machine at each start (#179, D58 in docs/decisions.md): the larger
// model where the measured tiers ran it in time, the small one everywhere else.
// The thresholds come from "Tier timing, repeated" in docs/experiments.md:
// qwen2.5-coder:14b answered in 9–10 s on the 16 GB, 8-core tier, whose
// /proc/meminfo reports 15,615 MiB, so the memory threshold sits just under it.
const (
	largeModel       = "qwen2.5-coder:14b"
	largeMinMemKiB   = 15 << 20 // 15 GiB, in the kB (KiB) /proc/meminfo counts in
	largeMinCores    = 8
	meminfoPath      = "/proc/meminfo"
	maxMeminfoLength = 1 << 20
)

// machine is what the choice reads about the hardware.
type machine struct {
	memKiB uint64 // MemTotal; valid only when memErr is nil
	memErr error
	cores  int
}

// modelChoice is the model to use and why, in words for the stderr line.
type modelChoice struct {
	model, reason string
}

// chooseModel picks the model. SYNAPSE_MODEL always wins and is used as given,
// installed or not (the pull hint covers a missing one). Otherwise the large
// model needs the memory and the cores and must be installed; anything
// unknown (memory unreadable, no cores reported, the model list unavailable)
// falls back to the small model, which runs in time on every tier measured.
func chooseModel(override string, m machine, installed func() ([]string, error)) modelChoice {
	if override != "" {
		return modelChoice{override, "set by SYNAPSE_MODEL"}
	}
	if m.memErr != nil {
		return modelChoice{defaultModel, fmt.Sprintf("memory unknown: %v", m.memErr)}
	}
	if m.cores < 1 {
		return modelChoice{defaultModel, fmt.Sprintf("core count unknown (%d)", m.cores)}
	}
	hw := fmt.Sprintf("%s GiB, %d cores", gib(m.memKiB), m.cores)
	if m.memKiB < largeMinMemKiB || m.cores < largeMinCores {
		return modelChoice{defaultModel, fmt.Sprintf("%s; %s needs 15 GiB and %d cores", hw, largeModel, largeMinCores)}
	}
	names, err := installed()
	if err != nil {
		return modelChoice{defaultModel, hw + ", but the installed models could not be listed"}
	}
	if !slices.Contains(names, largeModel) {
		return modelChoice{defaultModel, fmt.Sprintf("%s, but %s is not installed", hw, largeModel)}
	}
	return modelChoice{largeModel, hw}
}

// gib shows a kB count in GiB, rounded down to one decimal, so a machine just
// under the threshold never reads as being at it.
func gib(kib uint64) string {
	return strconv.FormatFloat(math.Floor(float64(kib)/(1<<20)*10)/10, 'f', 1, 64)
}

// readMachine reads this machine's memory and the cores this process may use.
func readMachine() machine {
	m := machine{cores: runtime.NumCPU()}
	f, err := os.Open(meminfoPath)
	if err != nil {
		m.memErr = err
		return m
	}
	defer f.Close()
	m.memKiB, m.memErr = parseMemTotal(io.LimitReader(f, maxMeminfoLength))
	return m
}

// parseMemTotal reads MemTotal from /proc/meminfo text. Anything but one
// positive whole number of kB is an error, never a guess.
func parseMemTotal(r io.Reader) (uint64, error) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		rest, ok := strings.CutPrefix(sc.Text(), "MemTotal:")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) != 2 || fields[1] != "kB" {
			return 0, fmt.Errorf("MemTotal line not in kB: %q", strings.TrimSpace(rest))
		}
		n, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("MemTotal not a whole number: %w", err)
		}
		if n == 0 {
			return 0, errors.New("MemTotal is zero")
		}
		return n, nil
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	return 0, errors.New("no MemTotal line")
}

// resolveModel is chooseModel on this machine, with the models Ollama has.
func resolveModel(ctx context.Context, list func(context.Context) ([]string, error)) modelChoice {
	return chooseModel(os.Getenv("SYNAPSE_MODEL"), readMachine(), func() ([]string, error) { return list(ctx) })
}
