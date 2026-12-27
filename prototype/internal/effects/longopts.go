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

// The tables below were read from each command's `--help` (GNU coreutils 9.x) and
// checked against the program. An option that takes its value only after "=" (mv
// --backup[=CONTROL], rm --interactive[=WHEN], tee --output-error[=MODE]) is in names
// but not in takes, because the next word is then an operand.
var (
	mvLongOpts = longOptSpec{
		names: []string{"backup", "debug", "exchange", "force", "interactive", "no-clobber",
			"no-copy", "strip-trailing-slashes", "suffix", "target-directory",
			"no-target-directory", "update", "verbose", "context", "help", "version"},
		takes: []string{"suffix", "target-directory"},
		short: "tS",
	}
	rmLongOpts = longOptSpec{
		names: []string{"force", "interactive", "one-file-system", "no-preserve-root",
			"preserve-root", "recursive", "dir", "verbose", "help", "version"},
	}
	rmdirLongOpts = longOptSpec{
		names: []string{"ignore-fail-on-non-empty", "parents", "verbose", "help", "version"},
	}
	mkdirLongOpts = longOptSpec{
		names: []string{"context", "mode", "parents", "verbose", "help", "version"},
		takes: []string{"mode"},
		short: "m",
	}
	touchLongOpts = longOptSpec{
		names: []string{"date", "help", "no-create", "no-dereference", "reference", "time", "version"},
		takes: []string{"date", "reference", "time"},
		short: "dtr",
	}
	truncateLongOpts = longOptSpec{
		names: []string{"help", "io-blocks", "no-create", "reference", "size", "version"},
		takes: []string{"reference", "size"},
		short: "sr",
	}
	teeLongOpts = longOptSpec{
		names: []string{"append", "help", "ignore-interrupts", "output-error", "version"},
	}
	shredLongOpts = longOptSpec{
		names: []string{"exact", "force", "help", "iterations", "random-source", "remove", "size",
			"verbose", "version", "zero"},
		takes: []string{"iterations", "random-source", "size"},
		short: "ns",
	}
	sortLongOpts = longOptSpec{
		names: []string{"batch-size", "buffer-size", "check", "compress-program", "debug",
			"dictionary-order", "field-separator", "files0-from", "general-numeric-sort", "help",
			"human-numeric-sort", "ignore-case", "ignore-leading-blanks", "ignore-nonprinting", "key",
			"merge", "month-sort", "numeric-sort", "output", "parallel", "random-sort",
			"random-source", "reverse", "sort", "stable", "temporary-directory", "unique",
			"version", "version-sort", "zero-terminated"},
		takes: []string{"batch-size", "buffer-size", "compress-program", "field-separator",
			"files0-from", "key", "output", "parallel", "random-source", "sort", "temporary-directory"},
		short: "otkTS",
	}
	uniqLongOpts = longOptSpec{
		names: []string{"all-repeated", "check-chars", "count", "group", "help", "ignore-case",
			"repeated", "skip-chars", "skip-fields", "unique", "version", "zero-terminated"},
		takes: []string{"check-chars", "skip-chars", "skip-fields"},
		short: "fsw",
	}
)

// opts reads the arguments with the spec's own list of options that take a value, so a
// rule and its expansion never disagree on which word is an operand.
func (s longOptSpec) opts(args []string) optSet {
	return parseOpts(args, s.short, s.takes...)
}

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
