package effects

import "strings"

// longOptSpec describes the options of one GNU command whose long options getopt_long
// lets be written as any unambiguous prefix (cp --deref, ln --no-deref).
type longOptSpec struct {
	names []string // every long option the command has
	takes []string // those that take a value, which may be the next word
	short string   // the short options that take a value
}

var (
	cpLongOpts = longOptSpec{
		names: []string{"archive", "attributes-only", "backup", "copy-contents", "debug", "force",
			"interactive", "link", "dereference", "no-clobber", "no-dereference", "preserve",
			"no-preserve", "parents", "recursive", "reflink", "remove-destination", "sparse",
			"strip-trailing-slashes", "symbolic-link", "suffix", "target-directory",
			"no-target-directory", "update", "verbose", "keep-directory-symlink",
			"one-file-system", "context", "help", "version"},
		takes: []string{"suffix", "target-directory", "no-preserve", "sparse"},
		short: "tS",
	}
	mvLongOpts = longOptSpec{
		names: []string{"backup", "debug", "exchange", "force", "interactive", "no-clobber",
			"no-copy", "strip-trailing-slashes", "suffix", "target-directory",
			"no-target-directory", "update", "verbose", "context", "help", "version"},
		takes: []string{"suffix", "target-directory"},
		short: "tS",
	}
	lnLongOpts = longOptSpec{
		names: []string{"backup", "directory", "force", "interactive", "logical", "no-dereference",
			"physical", "relative", "symbolic", "suffix", "target-directory", "no-target-directory",
			"verbose", "help", "version"},
		takes: []string{"suffix", "target-directory"},
		short: "tS",
	}
	installLongOpts = longOptSpec{
		names: []string{"backup", "compare", "directory", "debug", "group", "mode", "owner",
			"preserve-timestamps", "strip", "strip-program", "suffix", "target-directory",
			"no-target-directory", "verbose", "preserve-context", "context", "help", "version"},
		takes: []string{"group", "mode", "owner", "strip-program", "suffix", "target-directory"},
		short: "mgotS",
	}
)

// fullLongOpts rewrites c.args so every long option of the command is spelled in full,
// as getopt_long reads it. The rules look options up by their full names, so an
// abbreviation (cp --deref) was read as no option at all and the line was analysed as
// if it did not carry it (#472). A long option that matches none of the command's, or
// several, may mean anything on the system's own cp, so the line asks. It reports
// whether the arguments could be read.
func (st *state) fullLongOpts(c *call, spec longOptSpec) bool {
	takes := setOf(strings.Join(spec.takes, " "))
	out := make([]string, 0, len(c.args))
	for i := 0; i < len(c.args); i++ {
		a := c.args[i]
		switch {
		case a == "--":
			c.args = append(out, c.args[i:]...)
			return true
		case strings.HasPrefix(a, "--"):
			full, ok := longPrefix(a, spec.names)
			if !ok {
				st.unresolved(c, c.name+" "+a+" is not an option this analysis knows, or is ambiguous")
				return false
			}
			out = append(out, full)
			if name, _, has := strings.Cut(full[2:], "="); !has && takes[name] && i+1 < len(c.args) {
				i++
				out = append(out, c.args[i])
			}
		case len(a) > 1 && a[0] == '-':
			out = append(out, a)
			cl := a[1:]
			for j := 0; j < len(cl); j++ {
				if strings.Contains(spec.short, string(cl[j])) {
					if j+1 == len(cl) && i+1 < len(c.args) {
						i++
						out = append(out, c.args[i])
					}
					break
				}
			}
		default:
			out = append(out, a)
		}
	}
	c.args = out
	return true
}
