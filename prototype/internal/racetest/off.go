//go:build !race

// Package racetest reruns a test without the race detector, for the tests whose
// own limit the detector would otherwise be measured against.
package racetest

import "testing"

// Reran reports false: the test is already running without the race detector.
func Reran(*testing.T, ...string) bool { return false }
