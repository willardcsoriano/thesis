package main

import (
	"errors"
	"strings"
	"testing"
)

// gibKiB is n GiB in the kB /proc/meminfo counts in.
const gibKiB = 1 << 20

// cpx42 is MemTotal on the 16 GB tier the large model was timed on
// (prototype/pilot/live/2026-12-03-tier-cpx42-*/box.txt: 15615 MB, as MiB).
const cpx42KiB = 15615 * 1024

func installedList(names ...string) func() ([]string, error) {
	return func() ([]string, error) { return names, nil }
}

func TestChooseModel(t *testing.T) {
	both := installedList(defaultModel, largeModel)
	listFails := func() ([]string, error) { return nil, errors.New("connection refused") }
	cases := []struct {
		name      string
		override  string
		m         machine
		installed func() ([]string, error)
		model     string
		reason    string
	}{
		{"the tier 14B was timed on", "", machine{memKiB: cpx42KiB, cores: 8}, both, largeModel, "15.2 GiB, 8 cores"},
		{"exactly 15 GiB and 8 cores", "", machine{memKiB: 15 * gibKiB, cores: 8}, both, largeModel, "15.0 GiB, 8 cores"},
		{"1 kB under 15 GiB", "", machine{memKiB: 15*gibKiB - 1, cores: 8}, both, defaultModel, "14.9 GiB, 8 cores; qwen2.5-coder:14b needs 15 GiB and 8 cores"},
		{"7 cores", "", machine{memKiB: 64 * gibKiB, cores: 7}, both, defaultModel, "64.0 GiB, 7 cores; qwen2.5-coder:14b needs 15 GiB and 8 cores"},
		{"plenty of memory, 2 cores", "", machine{memKiB: 128 * gibKiB, cores: 2}, both, defaultModel, "128.0 GiB, 2 cores; qwen2.5-coder:14b needs 15 GiB and 8 cores"},
		{"many cores, little memory", "", machine{memKiB: 4 * gibKiB, cores: 64}, both, defaultModel, "4.0 GiB, 64 cores; qwen2.5-coder:14b needs 15 GiB and 8 cores"},
		{"large machine", "", machine{memKiB: 256 * gibKiB, cores: 96}, both, largeModel, "256.0 GiB, 96 cores"},
		{"14B not installed", "", machine{memKiB: cpx42KiB, cores: 8}, installedList(defaultModel), defaultModel, "15.2 GiB, 8 cores, but qwen2.5-coder:14b is not installed"},
		{"only a similarly named model installed", "", machine{memKiB: cpx42KiB, cores: 8}, installedList("qwen2.5-coder:14b-instruct-q8_0", "qwen2.5-coder:14"), defaultModel, "15.2 GiB, 8 cores, but qwen2.5-coder:14b is not installed"},
		{"the model list unavailable", "", machine{memKiB: cpx42KiB, cores: 8}, listFails, defaultModel, "15.2 GiB, 8 cores, but the installed models could not be listed"},
		{"memory unreadable", "", machine{memErr: errors.New("no MemTotal line"), cores: 8}, both, defaultModel, "memory unknown: no MemTotal line"},
		{"zero cores", "", machine{memKiB: cpx42KiB, cores: 0}, both, defaultModel, "core count unknown (0)"},
		{"negative cores", "", machine{memKiB: cpx42KiB, cores: -1}, both, defaultModel, "core count unknown (-1)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := chooseModel(c.override, c.m, c.installed)
			if got.model != c.model || got.reason != c.reason {
				t.Errorf("chooseModel = %q (%s), want %q (%s)", got.model, got.reason, c.model, c.reason)
			}
		})
		// SYNAPSE_MODEL wins in every case, as given, installed or not, and
		// without asking Ollama what is installed.
		t.Run(c.name+", overridden", func(t *testing.T) {
			asked := false
			got := chooseModel("llama3:8b", c.m, func() ([]string, error) { asked = true; return nil, nil })
			if got != (modelChoice{"llama3:8b", "set by SYNAPSE_MODEL"}) {
				t.Errorf("chooseModel with an override = %+v", got)
			}
			if asked {
				t.Error("the override asked Ollama for its models")
			}
		})
	}
}

// The small machines never ask Ollama: the list is needed only to confirm
// the large model is there.
func TestChooseModelAsksOllamaOnlyForTheLargeModel(t *testing.T) {
	asked := false
	chooseModel("", machine{memKiB: 8 * gibKiB, cores: 4}, func() ([]string, error) { asked = true; return nil, nil })
	if asked {
		t.Error("a machine below the thresholds asked Ollama for its models")
	}
}

func TestParseMemTotal(t *testing.T) {
	good := "MemTotal:       15995720 kB\nMemFree:          123 kB\n"
	if n, err := parseMemTotal(strings.NewReader(good)); err != nil || n != 15995720 {
		t.Errorf("parseMemTotal(real) = %d, %v", n, err)
	}
	if n, err := parseMemTotal(strings.NewReader("MemFree: 1 kB\nMemTotal: 42 kB\n")); err != nil || n != 42 {
		t.Errorf("MemTotal not first: %d, %v", n, err)
	}
	for name, text := range map[string]string{
		"empty":               "",
		"no MemTotal":         "MemFree: 123 kB\nSwapTotal: 1 kB\n",
		"no unit":             "MemTotal: 15995720\n",
		"another unit":        "MemTotal: 15 GB\n",
		"zero":                "MemTotal: 0 kB\n",
		"negative":            "MemTotal: -5 kB\n",
		"not a number":        "MemTotal: lots kB\n",
		"a fraction":          "MemTotal: 1.5 kB\n",
		"overflow":            "MemTotal: 99999999999999999999999 kB\n",
		"extra field":         "MemTotal: 1 kB extra\n",
		"a lookalike name":    "MemTotalX: 1 kB\n",
		"binary":              "\x00\xff\xfe",
		"a line past the cap": "MemFree: " + strings.Repeat("9", 70000) + " kB\nMemTotal: 1 kB\n",
	} {
		if n, err := parseMemTotal(strings.NewReader(text)); err == nil {
			t.Errorf("%s: parseMemTotal = %d, want an error", name, n)
		}
	}
}

func TestGiBRoundsDown(t *testing.T) {
	for kib, want := range map[uint64]string{15*gibKiB - 1: "14.9", 15 * gibKiB: "15.0", cpx42KiB: "15.2", 1: "0.0"} {
		if got := gib(kib); got != want {
			t.Errorf("gib(%d) = %s, want %s", kib, got, want)
		}
	}
}

// This machine's own reading parses, whatever the hardware: a dev VM or CI
// runner with a normal /proc must not fall back for an unreadable value.
func TestReadMachineOnThisHost(t *testing.T) {
	m := readMachine()
	if m.memErr != nil || m.memKiB == 0 || m.cores < 1 {
		t.Errorf("readMachine() = %+v", m)
	}
}
