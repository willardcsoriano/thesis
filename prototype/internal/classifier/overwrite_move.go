package classifier

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// An mv onto a file that is there replaces it, and a forced ln does the same
// (#568). The pre-run copy of a replaced file is what undo puts back.

// MvOverwriteTarget returns the absolute path of the file an mv would replace,
// if its last operand is a file that exists, for the copy to be taken before it
// runs. Like CpOverwriteTarget, it reads the line's text against wd.
func MvOverwriteTarget(cmd, wd string) (string, bool) {
	dst, overwrites := overwritesExisting(cmd, wd, mvInvocation)
	if !overwrites {
		return "", false
	}
	if filepath.IsAbs(dst) {
		return dst, true
	}
	return filepath.Join(wd, dst), true
}

var lnInvocation = regexp.MustCompile(`\bln\b[^|;&]*`)

// ForcedLinkReplaces reports an ln with -f whose link name is already there,
// and the name. The replaced file cannot be saved by a copy: undo would write
// the copy through the new link, so the line asks and says so instead.
func ForcedLinkReplaces(cmd, wd string) (string, bool) {
	seg := lnInvocation.FindString(readRedirects(cmd).args)
	if seg == "" {
		return "", false
	}
	force := false
	var args []string
	for _, f := range tokenizeShellWords(seg)[1:] {
		short := strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "--") && len(f) > 1
		switch {
		case f == "--force" || short && strings.Contains(f, "f"):
			force = true
		case strings.HasPrefix(f, "-") && f != "-":
		default:
			args = append(args, f)
		}
	}
	if !force || len(args) == 0 {
		return "", false
	}
	dst := args[len(args)-1]
	if len(args) == 1 {
		dst = filepath.Base(dst)
	}
	at := dst
	if !filepath.IsAbs(at) {
		at = filepath.Join(wd, at)
	}
	// A link into a folder is named after what it points at.
	if fi, err := os.Stat(at); err == nil && fi.IsDir() && len(args) > 1 {
		at = filepath.Join(at, filepath.Base(args[0]))
	}
	if _, err := os.Lstat(at); err != nil {
		return "", false
	}
	return dst, true
}

// MvSources returns the absolute paths an mv that replaces a file moves away,
// the names that are gone from the folder afterwards. They are saved like a
// removal, since the snapshot undo takes sees them vanish and cannot tell where
// they went: the file they replaced is saved by MvOverwriteTarget.
func MvSources(cmd, wd string) []string {
	if _, ok := MvOverwriteTarget(cmd, wd); !ok {
		return nil
	}
	var args []string
	for _, f := range tokenizeShellWords(mvInvocation.FindString(readRedirects(cmd).args))[1:] {
		if !strings.HasPrefix(f, "-") {
			args = append(args, f)
		}
	}
	var srcs []string
	for _, a := range args[:len(args)-1] {
		if !filepath.IsAbs(a) {
			a = filepath.Join(wd, a)
		}
		if _, err := os.Lstat(a); err == nil {
			srcs = append(srcs, a)
		}
	}
	return srcs
}
