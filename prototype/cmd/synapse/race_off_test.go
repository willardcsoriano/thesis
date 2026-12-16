//go:build !race

package main

import "testing"

// ranWithoutRace reports false: this build has no race detector.
func ranWithoutRace(*testing.T) bool { return false }
