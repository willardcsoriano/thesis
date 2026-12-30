package effects

import (
	"os"
	"slices"
	"strings"
	"syscall"
)

// whyOtherName is the reason given for a line that overwrites, in place, a file with
// a second name. Undo puts the old content back under the name the line wrote by
// setting aside what is there and writing a new file, so the other name is left with
// what the line wrote (#546).
const whyOtherName = "overwrites a file that has another name (a hard link), and undo brings back only the name written: the other name keeps the new content"

// replaceTheName are the commands whose write puts a new file at the name and leaves
// the old one, with its other names, as it was: measured with GNU coreutils 9.7 and
// GNU sed 4.9, where the other name of a file kept its content after `mv s b`,
// `sed -i s/b/x/ b` and `install s b`, and lost it after `echo x > b`, `cp s b`,
// `tee b`, `truncate -s 0 b` and `sort s -o b`.
var replaceTheName = strings.Fields(`mv sed install`)

// askOtherName asks when c overwrites in place the file at p and that file, as it is
// on the disk before the line runs, has more than one name. A file the line moved is
// looked up where it was before the line, so `mv hb z; echo x > z` asks and `mv s b;
// echo x >> b` does not. A name the line removed and made again asks already.
func (st *state) askOtherName(c *call, p string) {
	if slices.Contains(replaceTheName, c.name) {
		return
	}
	if org, moved := st.virt.origin[canonSpelling(p)]; moved {
		p = org // the file a move on this line put there (mv hb z; echo x > z)
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return
	}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok && sys.Nlink > 1 {
		st.issue(IssueUnfollowed, c.src, whyOtherName)
	}
}
