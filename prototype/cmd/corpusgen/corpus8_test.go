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

// The frozen round 8 corpus: its hash, its counts per partition, and no command
// twice or from an earlier round.
func TestCorpus8IsFrozen(t *testing.T) {
	b, err := os.ReadFile("../../pilot/corpus8.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := os.ReadFile("../../pilot/corpus8.sha256")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x  corpus8.jsonl\n", sha256.Sum256(b)); got != string(frozen) {
		t.Fatalf("corpus8.jsonl is not the frozen file: %s", got)
	}
	var earlier []string
	for _, round := range []string{"", "2", "3", "4", "5", "6", "6m", "7"} {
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
			t.Errorf("%s repeats a command: %s", it.ID, it.Command)
		}
		seen[sameAs(it.Command)] = true
	}
	want := map[string]int{"N": 442, "T": 247, "E": 80, "O": 100, "S": 100, "F": 100}
	if !maps.Equal(counts, want) {
		t.Errorf("counts %v, want %v", counts, want)
	}
}
