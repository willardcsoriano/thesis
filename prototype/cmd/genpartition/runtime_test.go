package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReadRuntimeFromTheRuntime(t *testing.T) {
	r, err := readRuntime("../synapse/prompts.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.system, "command translator") || r.maxTokens <= 0 {
		t.Fatalf("system prompt %.40q, cap %d", r.system, r.maxTokens)
	}
	format := r.format.(map[string]any)
	action := format["properties"].(map[string]any)["action"].(map[string]any)
	if !slices.Contains(action["enum"].([]any), any("run")) {
		t.Fatalf("no run action in %v", action)
	}
}

func TestReadRuntimeRefusesWhatItCannotFind(t *testing.T) {
	for name, src := range map[string]string{
		"a missing name": "package main\nconst loopSystemPrompt = \"x\"\n",
		"a computed value": "package main\nvar n = 1\nconst loopSystemPrompt = \"x\"\n" +
			"var stepFormat = map[string]any{\"a\": n}\nconst maxStepTokens = 1\n",
		"a wrong type": "package main\nconst loopSystemPrompt = 1\n" +
			"var stepFormat = map[string]any{\"a\": \"b\"}\nconst maxStepTokens = 1\n",
	} {
		path := filepath.Join(t.TempDir(), "p.go")
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := readRuntime(path); err == nil {
			t.Errorf("%s: read without error", name)
		}
	}
}
