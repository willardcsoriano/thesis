package classifier

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// An mv onto a file that is there replaces it, and a forced ln does the same
// (#568). The pre-run copy of a replaced file is what undo puts back.

// mvPlan reads every mv in the line against wd: the files each one replaces
// (the last operand when it is a file that is there, or a source's name inside
// a folder it moves into) and the sources of those that replace something.
func mvPlan(cmd, wd string) (replaced, sources []string) {
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(wd, p)
	}
	for _, seg := range mvInvocation.FindAllString(readRedirects(cmd).args, -1) {
		var args []string
		for _, f := range tokenizeShellWords(seg)[1:] {
			if !strings.HasPrefix(f, "-") {
				args = append(args, f)
			}
		}
		if len(args) < 2 {
			continue
		}
		dst, srcs := abs(args[len(args)-1]), args[:len(args)-1]
		fi, err := os.Stat(dst)
		if err != nil {
			continue
		}
		var hit []string
		if fi.IsDir() {
			for _, s := range srcs {
				at := filepath.Join(dst, filepath.Base(s))
				if _, err := os.Lstat(at); err == nil {
					hit = append(hit, at)
				}
			}
		} else {
			hit = []string{dst}
		}
		if len(hit) == 0 {
			continue
		}
		replaced = append(replaced, hit...)
		for _, s := range srcs {
			if _, err := os.Lstat(abs(s)); err == nil {
				sources = append(sources, abs(s))
			}
		}
	}
	return replaced, sources
}

// MvOverwriteTargets returns the absolute paths the mvs of a line would
// replace, for the copy to be taken before they run. Like CpOverwriteTarget, it
// reads the line's text against wd.
func MvOverwriteTargets(cmd, wd string) []string {
	replaced, _ := mvPlan(cmd, wd)
	return replaced
}

var lnInvocation = regexp.MustCompile(`\bln\b[^|;&]*`)

// ForcedLinkReplaces reports an ln with -f whose link name is already there,
// and the name. The replaced file cannot be saved by a copy: undo would write
// the copy through the new link, so the line asks and says so instead.
func ForcedLinkReplaces(cmd, wd string) (string, bool) {
	for _, seg := range lnInvocation.FindAllString(readRedirects(cmd).args, -1) {
		if dst, ok := forcedLinkReplaces(seg, wd); ok {
			return dst, true
		}
	}
	return "", false
}

func forcedLinkReplaces(seg, wd string) (string, bool) {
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
	// Links into a folder are named after what they point at.
	if fi, err := os.Stat(at); err == nil && fi.IsDir() && len(args) > 1 {
		for _, src := range args[:len(args)-1] {
			if _, err := os.Lstat(filepath.Join(at, filepath.Base(src))); err == nil {
				return dst, true
			}
		}
		return "", false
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
	_, sources := mvPlan(cmd, wd)
	return sources
}
