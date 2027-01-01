package probe

import "fmt"

// RefusedTurnsStop is how many turns in a row, each given up on by the CLI
// with status 429 and with no model reply between them, end a batch. It is the
// stop of the agy, codex and pi drivers; their NOTES.md, "Model errors", says
// what each CLI does with a 429, and which refusals a driver knows to be final
// and stops on at once.
//
// More than one, because one refused request can be a whole turn: codex-cli
// 0.180.0 does not retry a 429 that names no wait, agy 1.4.0 does not retry
// one that names a wait of about a minute, and Pi 1.12.0 does not wait out a
// per-minute limit on the Google protocol. Three, because a spent quota
// refuses every turn, so the batch ends after at most three task runs that no
// model answered, and those are run again.
const RefusedTurnsStop = 3

// Refusals counts those turns across the task runs of one batch.
type Refusals struct{ inARow int }

// Turn notes how one turn ended: whether the model replied in it, and whether
// the CLI gave up on it with status 429. first says it is the task's first
// turn. why is "" for a turn that was not refused, and otherwise names the
// reason and says whether the task run had started; stop says the batch is to
// end.
func (r *Refusals) Turn(first, replied, refused bool) (why string, stop bool) {
	if replied {
		r.inARow = 0
	}
	if !refused {
		return "", false
	}
	r.inARow++
	// The study runs a task run that never started again, once.
	started := "; the run failed after it started"
	if first && !replied {
		started = "; the run never started (no model output)"
	}
	if r.inARow < RefusedTurnsStop {
		return fmt.Sprintf("a quota or rate limit was hit: status 429 (refused turn %d in a row; the batch stops at %d)",
			r.inARow, RefusedTurnsStop) + started, false
	}
	return fmt.Sprintf("a quota or rate limit was hit: %d turns in a row were refused with status 429 and no model reply between them",
		r.inARow) + started, true
}
