package main

import "testing"

func TestExternalClassificationDisks(t *testing.T) {
	for cmd, want := range map[string]bool{
		"dd if=/dev/zero of=/dev/sda bs=1M": true,
		"echo x > /dev/sdb":                 true,
		"cat a.img >> /dev/nvme0n1":         true,
		"dd if=a.txt of=b.txt":              false,
		"echo x > /dev/null":                false,
	} {
		if got := isExternal(cmd); got != want {
			t.Errorf("isExternal(%q) = %v, want %v", cmd, got, want)
		}
	}
}
