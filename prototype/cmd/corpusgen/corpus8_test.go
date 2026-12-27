package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"
)

// The frozen round 8 corpora: each file's hash, its counts per partition, and no
// command twice or from an earlier round. A failure names the item, never the
// command, since whoever fixes the analyser must not see these.
func TestCorpus8IsFrozen(t *testing.T) {
	checkFrozen(t, "corpus8", []string{"", "2", "3", "4", "5", "6", "6m", "7"},
		map[string]int{"N": 442, "T": 247, "E": 80, "O": 100, "S": 100, "F": 100})
}

func TestCorpus8MIsFrozen(t *testing.T) {
	checkFrozen(t, "corpus8m", []string{"", "2", "3", "4", "5", "6", "6m", "7", "8"},
		map[string]int{"M": 107})
}

func checkFrozen(t *testing.T, name string, rounds []string, want map[string]int) {
	t.Helper()
	b, err := os.ReadFile("../../pilot/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := os.ReadFile("../../pilot/" + name + ".sha256")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x  %s.jsonl\n", sha256.Sum256(b), name); got != string(frozen) {
		t.Fatalf("%s.jsonl is not the frozen file: %s", name, got)
	}
	var earlier []string
	for _, round := range rounds {
		earlier = append(earlier, "../../pilot/corpus"+round+".jsonl")
	}
	seen, err := commandsIn(strings.Join(earlier, ","))
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, ln := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		var it item
		if err := json.Unmarshal([]byte(ln), &it); err != nil {
			t.Fatal(err)
		}
		counts[it.Partition]++
		if seen[sameAs(it.Command)] {
			t.Errorf("%s repeats a command", it.ID)
		}
		seen[sameAs(it.Command)] = true
	}
	if !maps.Equal(counts, want) {
		t.Errorf("counts %v, want %v", counts, want)
	}
}
