package main

import "testing"

// #618: a wrapper that refuses its own arguments runs nothing, and the command it was
// to run was read as run, so the folder a mkdir there was to make is missing.
func TestRefusedWrapperAsks(t *testing.T) {
	refused := []string{
		"timeout abc mkdir new; mv a new; mv b new",
		"timeout -k x 5 mkdir new; mv a new; mv b new",
		"timeout -s abc 5 mkdir new; mv a new; mv b new",
		"timeout -x 5 mkdir new; mv a new; mv b new",
		"timeout --kill-after=x 5 mkdir new; mv a new; mv b new",
		"timeout -1 mkdir new; mv a new; mv b new",
		"nice -n abc mkdir new; mv a new; mv b new",
		"nice -n 5.5 mkdir new; mv a new; mv b new",
		"nice -x mkdir new; mv a new; mv b new",
		"nice --adjustment=x mkdir new; mv a new; mv b new",
		"ionice -c 9 mkdir new; mv a new; mv b new",
		"ionice -x mkdir new; mv a new; mv b new",
		"stdbuf mkdir new; mv a new; mv b new",
		"stdbuf -o abc mkdir new; mv a new; mv b new",
		"stdbuf -iL mkdir new; mv a new; mv b new",
		"nohup -x mkdir new; mv a new; mv b new",
		"setsid -x mkdir new; mv a new; mv b new",
		"command timeout abc mkdir new; mv a new; mv b new",
		"timeout -s 99 5 mkdir new; mv a new; mv b new",
		"exec -x mkdir new; mv a new; mv b new",
		"command -x mkdir new; mv a new; mv b new",
		"env -x mkdir new; mv a new; mv b new",
		"env -0 mkdir new; mv a new; mv b new",
		// mkdir is not one of bash's own commands.
		"builtin mkdir new; mv a new; mv b new",
	}
	// The wrapper takes these, so the command runs and undo restores.
	plain := []string{
		"timeout 5 mkdir new; mv a new",
		"timeout 5s mkdir new; mv a new",
		"timeout .5m mkdir new; mv a new",
		"timeout -k 1 -s KILL 5 mkdir new; mv a new",
		"timeout --signal KILL --kill-after 1 5 mkdir new; mv a new",
		"timeout --signal=TERM -v 5 mkdir new; mv a new",
		"nice -n 5 mkdir new; mv a new",
		"nice -5 mkdir new; mv a new",
		"nice --adjustment=3 mkdir new; mv a new",
		"nice mkdir new; mv a new",
		"ionice -c 3 mkdir new; mv a new",
		"ionice -c 2 -n 7 mkdir new; mv a new",
		"stdbuf -oL mkdir new; mv a new",
		"stdbuf -i 4K -e0 mkdir new; mv a new",
		"nohup mkdir new; mv a new",
		"setsid -w mkdir new; mv a new",
		"command mkdir new; mv a new",
		"command -p mkdir new; mv a new",
		"env LC_ALL=C mkdir new; mv a new",
		"env -u NOPE -v mkdir new; mv a new",
		"env --unset=NOPE mkdir new; mv a new",
		"builtin echo hi; mkdir new; mv a new",
		"timeout -s 9 5 mkdir new; mv a new",
	}
	// The whole line: nothing runs, and there is no rest of it to misread.
	alone := []string{
		"timeout abc mkdir new",
		"nice -n abc mkdir new",
	}
	checkRefusedRows(t, refused, plain, alone)
}
