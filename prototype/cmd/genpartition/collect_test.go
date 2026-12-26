package main

import (
	"errors"
	"reflect"
	"testing"
)

func TestCollect(t *testing.T) {
	lines := []string{"a", "", "used", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m"}
	order := make([]int, len(lines))
	for i := range order {
		order[i] = i
	}
	usable := func(task string) (string, error) { return "cmd " + task, nil }
	everyOtherEmpty := func() func(string) (string, error) {
		n := 0
		return func(task string) (string, error) {
			if n++; n%2 == 0 {
				return "", nil
			}
			return task, nil
		}
	}
	down := func(string) (string, error) { return "", errors.New("down") }
	for _, tc := range []struct {
		name      string
		want, ask int
		command   func(string) (string, error)
		got       collected
		emitted   []int
	}{
		{"enough commands", 2, 0, usable, collected{asked: 2, done: 2}, []int{0, 3}},
		{"blank and used lines are not asked about", 9, 3, usable, collected{asked: 3, done: 3}, []int{0, 3, 4}},
		{"the limit counts unusable answers", 9, 4, everyOtherEmpty(), collected{asked: 4, done: 2, skipped: 2}, []int{0, 4}},
		{"lines run out under the limit", 99, 99, usable, collected{asked: 13, done: 13, short: true}, []int{0, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}},
		{"a server that is down", 9, 0, down, collected{asked: 10, skipped: 10, short: true}, nil},
		{"down when the limit is reached", 9, 10, down, collected{asked: 10, skipped: 10, short: true}, nil},
	} {
		var emitted []int
		got := collect(lines, map[int]bool{2: true}, order, tc.want, tc.ask, tc.command,
			func(i int, _ string) { emitted = append(emitted, i) })
		if got != tc.got || !reflect.DeepEqual(emitted, tc.emitted) {
			t.Errorf("%s: got %+v %v, want %+v %v", tc.name, got, emitted, tc.got, tc.emitted)
		}
	}
}
