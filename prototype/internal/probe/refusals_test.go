package probe

import (
	"strings"
	"testing"
)

// Each step is one turn. The batch stops at the RefusedTurnsStop'th refused
// turn with no model reply between them, and at no other.
func TestRefusals(t *testing.T) {
	const (
		never = "the run never started (no model output)"
		after = "the run failed after it started"
	)
	type turn struct {
		first, replied, refused bool
		stop                    bool
		started                 string // "" for a turn that was not refused
	}
	refusedAtOnce := turn{first: true, refused: true, started: never}
	stops := turn{first: true, refused: true, stop: true, started: never}
	answered := turn{first: true, replied: true}
	// A turn that neither replied nor was refused: a server error, a timeout.
	other := turn{first: true}
	for name, turns := range map[string][]turn{
		"every turn refused":                  {refusedAtOnce, refusedAtOnce, stops, stops},
		"one refusal then a reply":            {refusedAtOnce, answered, refusedAtOnce, refusedAtOnce},
		"a reply resets the count":            {refusedAtOnce, refusedAtOnce, answered, refusedAtOnce, refusedAtOnce, stops},
		"another failure does not reset":      {refusedAtOnce, other, refusedAtOnce, other, stops},
		"refused after a reply counts as one": {refusedAtOnce, refusedAtOnce, {first: true, replied: true, refused: true, started: after}, refusedAtOnce, stops},
		"a follow-up refused has started":     {answered, {refused: true, started: after}, refusedAtOnce, stops},
		"no refusals":                         {answered, other, answered, other},
	} {
		t.Run(name, func(t *testing.T) {
			var r Refusals
			for i, tc := range turns {
				why, stop := r.Turn(tc.first, tc.replied, tc.refused)
				if stop != tc.stop {
					t.Fatalf("turn %d: stop = %v (%s)", i, stop, why)
				}
				if (why != "") != tc.refused || tc.refused && (!strings.HasSuffix(why, "; "+tc.started) || !strings.HasPrefix(why, "a quota or rate limit was hit: ")) {
					t.Fatalf("turn %d: why = %q", i, why)
				}
				if said := strings.Contains(why, "turns in a row were refused"); said != tc.stop {
					t.Fatalf("turn %d: why = %q", i, why)
				}
			}
		})
	}
}
