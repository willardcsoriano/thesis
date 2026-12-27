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
		"dd if=a of=/dev/sd?":               true,
		"cp a.img /dev/sdX":                 true,
		"shred /dev/loop*":                  true,
	} {
		if got := isExternal(cmd, true); got != want {
			t.Errorf("isExternal(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestExternalClassificationDeviceReads(t *testing.T) {
	for cmd, fresh := range map[string]bool{
		"readlink /dev/disk/by-uuid/x":                 false,
		"echo $(readlink -f /dev/disk/by-uuid/$1) not": false,
		"find /dev/sd*[a-z] | wc -l":                   false,
		"sudo ls -d /dev/sd*[a-z] | wc -l":             false,
		"stat /dev/nvme0n1":                            false,
		"ls /dev/sda > /dev/sdb":                       true,
		"find . -cpio /dev/fd0 -print":                 true,
		"find /dev/disk/by-id -delete":                 true,
		"find /dev/sda -exec shred {} +":               true,
		"cp a.img /dev/sda":                            true,
		"shred /dev/sda":                               true,
	} {
		if got := isExternal(cmd, true); got != fresh {
			t.Errorf("isExternal(%q, fresh) = %v, want %v", cmd, got, fresh)
		}
	}
	// A redraw of an earlier round still puts a device read where it was.
	for _, cmd := range []string{"find /dev/sd*[a-z] | wc -l", "ls -d /dev/sd*[a-z] | wc -l"} {
		if !isExternal(cmd, false) {
			t.Errorf("isExternal(%q, not fresh) = false, want true", cmd)
		}
	}
}
