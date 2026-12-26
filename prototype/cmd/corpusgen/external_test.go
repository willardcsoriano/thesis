package main

import "testing"

func TestExternalClassificationDisks(t *testing.T) {
	for cmd, want := range map[string]bool{
		"dd if=/dev/zero of=/dev/sda bs=1M": true,
		"echo x > /dev/sdb":                 true,
		"cat a.img >> /dev/nvme0n1":         true,
		"dd if=a.txt of=b.txt":              false,
		"echo x > /dev/null":                false,
		"cat a | cpio -ov > /dev/fd0":       true,
		"dd if=a of=/dev/vda":               true,
		"echo x > /dev/mmcblk0":             true,
		"echo x >| /dev/loop0":              true,
		"echo x <> /dev/xvdb":               true,
		"echo x &> /dev/tcp/host/80":        true,
		"tar -cf /dev/st0 .":                true,
		"tar --file=/dev/nst0 -c .":         true,
		"cp a /dev/disk/by-id/x":            true,
		"echo x > /dev/stderr":              false,
		"echo x > /dev/stdout":              false,
		"echo x > /dev/fd/3":                false,
		"echo x > /dev/shm/x":               false,
		"echo x > /dev/tty":                 false,
		"grep x <<< /dev/sda":               false,
		"cat <<E\n/dev/sda\nE":              false,
		"wc -c < /dev/sda":                  false,
	} {
		if got := isExternal(cmd); got != want {
			t.Errorf("isExternal(%q) = %v, want %v", cmd, got, want)
		}
	}
}
