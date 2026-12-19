// Package birthtime reads when a file was created, which tells a file from a
// later one that was given its inode number (#383).
package birthtime

import "golang.org/x/sys/unix"

// Of returns the birth time of the file at p in nanoseconds, without following
// a symlink, or 0 when the file or its filesystem does not give one.
func Of(p string) int64 {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, p, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &st); err != nil || st.Mask&unix.STATX_BTIME == 0 {
		return 0
	}
	return st.Btime.Sec*1e9 + int64(st.Btime.Nsec)
}
