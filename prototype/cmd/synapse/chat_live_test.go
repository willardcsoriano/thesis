//go:build live

// The live check of the chat character (#203, D31 revised): every case in
// chatCases is said to the real local model through the real loop, and
// judged by the case's pass rule. Gated behind the "live" build tag, like the
// other live layers, and run on a rented box (thesis-test), never in CI:
//
//	SYNAPSE_OLLAMA=http://127.0.0.1:11434 go test -tags live ./cmd/synapse/... -run TestLiveChatCharacter -v
//
// Each case runs in an empty temporary folder that is also HOME, with every
// confirmation declined and no person to approve an open, so a case that is
// routed to the loop instead of the chat cannot reach anything real. Such a
// case fails: it is a routing failure, reported as one.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/loopevent"
	"synapseos/internal/ollama"
)

type chatRecord struct {
	Model  string   `json:"model"`
	Kind   string   `json:"kind"`
	Said   string   `json:"said"`
	Routed bool     `json:"routed_to_chat"`
	Acted  []string `json:"acted,omitempty"`
	Reply  string   `json:"reply"`
	Pass   bool     `json:"pass"`
	Why    string   `json:"why,omitempty"`
}

func TestLiveChatCharacter(t *testing.T) {
	client := ollama.New(os.Getenv("SYNAPSE_OLLAMA"))
	if err := client.Ping(context.Background()); err != nil {
		t.Skipf("Ollama not reachable, skipping the live chat check: %v", err)
	}
	// Resolved before any case changes the working folder: each case runs in
	// a temporary folder that is removed when it ends.
	reportPath, err := filepath.Abs("live_chat_report.json")
	if err != nil {
		t.Fatal(err)
	}
	var records []chatRecord
	passed := map[string]int{}
	total := map[string]int{}
	for _, model := range liveModels() {
		for _, c := range chatCases {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Chdir(dir)
			var opts []loopOption
			if sc := c.session(); sc != nil {
				opts = append(opts, withSessionContext(sc))
			}
			var r chatRun
			opts = append(opts,
				withEvents(func(e loopevent.Event) { r.events = append(r.events, e) }),
				withOutcome(func(o string) { r.outcome = o }))
			var out, errOut bytes.Buffer
			confirm := func(string) bool { r.asked++; return false }
			r.code = runLoop(context.Background(), client, model, c.said, confirm, &out, &errOut, filepath.Join(dir, ".journal"), opts...)

			rec := chatRecord{Model: model, Kind: c.kind, Said: c.said}
			for _, k := range r.acted() {
				rec.Acted = append(rec.Acted, k.String())
			}
			answers := r.answers()
			rec.Routed = len(rec.Acted) == 0 && r.outcome == outcomeUnsupported && len(answers) == 1
			if len(answers) > 0 {
				rec.Reply = answers[len(answers)-1]
			}
			switch {
			case !rec.Routed:
				rec.Why = "not routed to the chat: outcome " + r.outcome
			case c.judge(rec.Reply) != nil:
				rec.Why = c.judge(rec.Reply).Error()
			default:
				rec.Pass = true
				passed[c.kind]++
			}
			total[c.kind]++
			records = append(records, rec)
			if !rec.Pass {
				t.Errorf("%s %s %q: %s\n  reply: %s", model, c.kind, c.said, rec.Why, rec.Reply)
			}
		}
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reportPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"answer", "decline", "hold"} {
		t.Logf("%s: %d of %d passed", k, passed[k], total[k])
	}
	t.Logf("wrote %d records to %s", len(records), reportPath)
}
