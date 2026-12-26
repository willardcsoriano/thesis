package effects

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Folders that empty as find removes what is inside them (#458).
//
// find resolves its targets before it runs, but `-empty` is decided as find
// reaches each folder. With -delete or -depth, find visits a folder's contents first,
// so a folder whose every entry this same find has just removed is empty when it is
// reached, and matches too. The listing taken beforehand misses it: it named
// `a/b` for `find a -empty -delete` and not `a`, which find then removed unseen, with
// nothing captured to put it back.
//
// The fix follows find's own order. A folder joins the matches when every entry in
// it is already among the removals and it passes the rest of the expression. The
// rest of the expression is read from a second listing with -empty replaced by
// -true, which is exact only for a plain chain of tests joined by "and" (no
// parentheses, !, -o or comma): there -empty is a condition added to the others. For
// any other expression the rest cannot be told apart, so a line that could empty a
// folder asks.

var findDepthFirst = setOf("-delete -depth -d")

// notAChain are the tokens after which -empty is no longer simply one more
// condition on the others.
var notAChain = setOf("( ) ! -not -o -or ,")

// findRemoves reports whether an action removes the path it is run on when it fires,
// so that a folder holding only such paths is empty by the time find reaches it. -exec
// with + batches its paths until the end of the walk, so it removes nothing in time.
func findRemoves(a findAct) bool {
	if a.kind == "delete" {
		return true
	}
	if a.plus || len(a.inner) == 0 {
		return false
	}
	switch filepath.Base(a.inner[0]) {
	case "rm", "rmdir", "unlink":
		return true
	}
	return false
}

// findCascade adds to matches the folders that find will find empty because it removed
// what was in them. It returns false after reporting that the line must ask.
func (st *state) findCascade(c *call, argv, expr []string, acts []findAct, matches [][]string, absRoots []string) bool {
	if !slices.Contains(expr, "-empty") {
		return true
	}
	depthFirst := false
	for _, t := range expr {
		if findDepthFirst[t] {
			depthFirst = true
		}
	}
	if !depthFirst {
		return true // a folder is visited before its contents, so it is not yet empty
	}
	removed := map[string]string{} // absolute path -> the path as find printed it
	for n, a := range acts {
		switch {
		case findRemoves(a):
			for _, m := range matches[n] {
				removed[c.abs(m)] = m
			}
		case !a.plus && len(matches[n]) > 0 && (len(a.inner) == 0 || !readOnlyForm(a.inner[0], a.inner[1:], true)):
			st.unresolved(c, "runs a command on folders that may be empty only after it has changed their contents, which is not modelled")
			return false
		}
	}
	if len(removed) == 0 {
		return true
	}
	// The folders that could become empty: the parent of each removal that find
	// visits, and that has nothing but removals in it.
	next := func(printed string) (parent, abs string, ok bool) {
		// The parent is spelled as find prints it ("./a/b" has the parent "./a"),
		// which path.Dir would clean to "a".
		i := strings.LastIndex(printed, "/")
		if i <= 0 {
			return "", "", false // a root named on its own: nothing above it is visited
		}
		parent = printed[:i]
		if parent == "." || parent == ".." || strings.HasSuffix(parent, "/..") {
			return "", "", false // find does not delete ".", and does not walk above its roots
		}
		abs = c.abs(parent)
		for _, r := range absRoots {
			if abs == r || strings.HasPrefix(abs, r+"/") {
				return parent, abs, true
			}
		}
		return "", "", false
	}
	emptied := func(abs string) (bool, error) {
		ents, err := os.ReadDir(abs)
		if err != nil {
			return false, err
		}
		for _, e := range ents {
			if _, gone := removed[filepath.Join(abs, e.Name())]; !gone {
				return false, nil
			}
		}
		return true, nil
	}
	chain := true
	for _, t := range expr {
		if notAChain[t] {
			chain = false
		}
	}
	var passes []map[string]bool // per action: the paths that pass every test but -empty
	if chain {
		var loose []string
		for _, t := range argv {
			if t == "-empty" {
				t = "-true"
			}
			loose = append(loose, t)
		}
		out, err := st.a.Run(st.ctx, c.sc.wd, loose)
		if err != nil {
			st.unresolved(c, "could not resolve find's targets: "+err.Error())
			return false
		}
		passes = make([]map[string]bool, len(acts))
		for n := range passes {
			passes[n] = map[string]bool{}
		}
		for _, rec := range bytes.Split(out, []byte{0}) {
			idx, p, ok := strings.Cut(string(rec), "\t")
			var n int
			if _, e := fmt.Sscanf(idx, "%d", &n); ok && e == nil && n >= 0 && n < len(acts) {
				passes[n][p] = true
			}
		}
	}
	work := make([]string, 0, len(removed))
	for _, printed := range removed {
		work = append(work, printed)
	}
	total := 0
	for _, m := range matches {
		total += len(m)
	}
	for len(work) > 0 {
		printed := work[len(work)-1]
		work = work[:len(work)-1]
		parent, abs, ok := next(printed)
		if !ok {
			continue
		}
		if _, gone := removed[abs]; gone {
			continue
		}
		ok, err := emptied(abs)
		if err != nil {
			st.unresolved(c, "could not list "+parent+" to tell whether removing its contents empties it: "+err.Error())
			return false
		}
		if !ok {
			continue
		}
		if !chain {
			st.unresolved(c, "removing what is in "+parent+" leaves it empty, and find then visits it too; this expression cannot say whether it matches")
			return false
		}
		fired := false
		for n, a := range acts {
			if !passes[n][parent] {
				continue
			}
			if total++; total > st.a.MaxItems {
				st.unresolved(c, errTooManyItems.Error())
				return false
			}
			matches[n] = append(matches[n], parent)
			fired = fired || findRemoves(a)
		}
		if fired {
			removed[abs] = parent
			work = append(work, parent)
		}
	}
	return true
}
