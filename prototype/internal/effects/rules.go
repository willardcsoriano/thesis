package effects

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ---- option parsing ----

type optSet struct {
	flags    map[string]string
	given    []givenValue // every value an option was given, in line order
	order    []string     // every option's name, in line order, so the last of a set wins
	operands []string
}

type givenValue struct{ name, val string }

// parseOpts splits GNU-style arguments. short lists the single-letter options that
// take a value; long lists the long options that do.
func parseOpts(args []string, short string, long ...string) optSet {
	o := optSet{flags: map[string]string{}}
	takes := map[string]bool{}
	for _, l := range long {
		takes[l] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			o.operands = append(o.operands, args[i+1:]...)
			return o
		case strings.HasPrefix(a, "--"):
			name, val, has := strings.Cut(a[2:], "=")
			o.order = append(o.order, name)
			if !has && takes[name] && i+1 < len(args) {
				i++
				val, has = args[i], true
			}
			o.flags[name] = val
			if has {
				o.given = append(o.given, givenValue{name, val})
			}
		case len(a) > 1 && a[0] == '-':
			cl := a[1:]
			for j := 0; j < len(cl); j++ {
				ch := string(cl[j])
				o.order = append(o.order, ch)
				if strings.Contains(short, ch) {
					val := cl[j+1:]
					if val == "" && i+1 < len(args) {
						i++
						val = args[i]
					}
					o.flags[ch] = val
					o.given = append(o.given, givenValue{ch, val})
					break
				}
				o.flags[ch] = ""
			}
		default:
			o.operands = append(o.operands, a)
		}
	}
	return o
}

// lastOf returns whichever of keys was given last, or "" if none was.
func (o optSet) lastOf(keys ...string) string {
	for i := len(o.order) - 1; i >= 0; i-- {
		if slices.Contains(keys, o.order[i]) {
			return o.order[i]
		}
	}
	return ""
}

func (o optSet) has(keys ...string) bool {
	for _, k := range keys {
		if _, ok := o.flags[k]; ok {
			return true
		}
	}
	return false
}

func (o optSet) val(keys ...string) (string, bool) {
	for _, k := range keys {
		if v, ok := o.flags[k]; ok {
			return v, true
		}
	}
	return "", false
}

// lastValue is the value given last to any of the options, for spellings of one
// option that override each other. An option given bare, such as --backup, gives no
// value and so does not take back one given before it, as in GNU cp and mv.
func (o optSet) lastValue(keys ...string) (string, bool) {
	for i := len(o.given) - 1; i >= 0; i-- {
		if slices.Contains(keys, o.given[i].name) {
			return o.given[i].val, true
		}
	}
	return "", false
}

// values is every value given to any of the options, for a rule that does not rely
// on which of them wins.
func (o optSet) values(keys ...string) []string {
	var vals []string
	for _, g := range o.given {
		if slices.Contains(keys, g.name) {
			vals = append(vals, g.val)
		}
	}
	return vals
}

func setOf(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

// ---- the read-only allowlist ----

// roAlways are commands whose every form is read-only for the filesystem. Editors
// and pagers are here because opening a file in one is the user's own act, not the
// system's. The list is deliberately an allowlist: a command not named here, and
// not modelled by a rule, is unknown, and unknown asks.
var roAlways = setOf(`ls cat head tail wc cut tr paste join comm nl rev tac fold fmt expand unexpand basename dirname realpath
readlink stat which whereis type whoami id groups uname uptime cal free ps pgrep top htop netstat ping
traceroute tracepath dig nslookup host printenv echo printf pwd true false test [ expr bc seq yes sleep
wait md5sum sha1sum sha224sum sha256sum sha384sum sha512sum b2sum cksum sum od hexdump strings nm ldd
lsblk lscpu lsusb lspci alias unalias help apropos whatis locate column jq more most nano pstree rgrep set
shopt unset shift return exit break continue trap umask ulimit hash read mapfile readarray getopts let :
diff cmp du df egrep fgrep grep zgrep zegrep zfgrep zcat bzcat xzcat lzcat pidof nproc tty stty clear
reset tput sync env arch lsmod logname users w who last finger getent whois iostat vmstat mpstat lsattr
getfacl`)

var (
	sedWriteCmd  = regexp.MustCompile(`(?m)(^|[;{}\n])\s*([0-9$]+(,[0-9$]+)?|/[^/]*/)?!?\s*[wWe](\s|$)`)
	sedWriteFlag = sedFlagPatterns()
	awkUnsafe    = regexp.MustCompile(`system\s*\(|\bprintf?\b[^;}\n]*[>|]|\|\s*&?\s*getline`)
)

// sedFlagPatterns matches an s command whose flags include w (write file) or e
// (execute). Go's regexp has no backreferences, so there is one pattern per
// common delimiter.
func sedFlagPatterns() []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, d := range []string{"/", "|", "#", ",", ":", "@"} {
		q := regexp.QuoteMeta(d)
		part := `(?:[^` + q + `\\]|\\.)*`
		out = append(out, regexp.MustCompile(`s`+q+part+q+part+q+`[gpiImM0-9]*[we](?:\s|;|\}|$)`))
	}
	return out
}

func matchesAny(res []*regexp.Regexp, s string) bool {
	for _, r := range res {
		if r.MatchString(s) {
			return true
		}
	}
	return false
}

// readOnlyForm reports whether name invoked with args cannot change the
// filesystem. argsKnown is false when the arguments could not be expanded, in
// which case only commands read-only in every form qualify.
func readOnlyForm(name string, args []string, argsKnown bool) bool {
	if roAlways[name] {
		return true
	}
	if !argsKnown {
		return false
	}
	if _, unknown := unknownLongOpt(name, args); unknown {
		return false // sed --in-pl edits the file, and reads here as no option (#491)
	}
	if writes, ok := writingForms[name]; ok {
		return !writes(args)
	}
	o := parseOpts(args, "")
	switch name {
	case "sed":
		in, writes, _ := sedInfo(args)
		return !in && !writes
	case "awk", "gawk", "mawk", "nawk":
		in, prog, _ := awkInfo(args)
		return !in && prog != "" && !awkUnsafe.MatchString(prog)
	case "sort":
		return !hasShort(args, "o") && !hasLong(args, "output", "compress-program")
	case "uniq":
		return len(o.operands) <= 1
	case "xxd":
		return len(o.operands) <= 1 && !o.has("r", "revert")
	case "tar":
		m, _, _, _ := tarArgs(args)
		return m == 't' || m == 'd'
	case "unzip":
		return o.has("l", "Z", "t", "v", "p", "z", "c")
	case "curl":
		return !curlWrites(args) && !curlSends(args)
	case "wget":
		return wgetReadOnly(args)
	case "git":
		return gitReadOnly(args)
	case "base64", "base32":
		return !o.has("o")
	}
	return false
}

func hasAny(args []string, keys ...string) bool {
	for _, a := range args {
		for _, k := range keys {
			if a == k {
				return true
			}
		}
	}
	return false
}

// sedInfo reports whether the sed invocation edits in place, whether its script
// contains a write or execute command, and which operands are files.
func sedInfo(args []string) (inPlace, writes bool, files []string) {
	var scripts []string
	var operands []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--in-place" || strings.HasPrefix(a, "--in-place="):
			inPlace = true
		case a == "--expression":
			if i+1 < len(args) {
				i++
				scripts = append(scripts, args[i])
			}
		case strings.HasPrefix(a, "--expression="):
			scripts = append(scripts, strings.TrimPrefix(a, "--expression="))
		case a == "--file" || strings.HasPrefix(a, "--file="):
			writes = true // script text unknown
			if a == "--file" {
				i++
			}
		case strings.HasPrefix(a, "--"):
		case len(a) > 1 && a[0] == '-':
			cl := a[1:]
		cluster:
			for j := 0; j < len(cl); j++ {
				switch cl[j] {
				case 'i':
					inPlace = true
					break cluster
				case 'e':
					if rest := cl[j+1:]; rest != "" {
						scripts = append(scripts, rest)
					} else if i+1 < len(args) {
						i++
						scripts = append(scripts, args[i])
					}
					break cluster
				case 'f':
					writes = true
					if cl[j+1:] == "" {
						i++
					}
					break cluster
				case 'l':
					if cl[j+1:] == "" {
						i++
					}
					break cluster
				}
			}
		default:
			operands = append(operands, a)
		}
	}
	if len(scripts) == 0 && len(operands) > 0 {
		scripts = operands[:1]
		operands = operands[1:]
	}
	files = operands
	for _, s := range scripts {
		if sedWriteCmd.MatchString(s) || matchesAny(sedWriteFlag, s) {
			writes = true
		}
	}
	return
}

// awkInfo reports whether awk edits in place, its program text, and its file operands.
func awkInfo(args []string) (inPlace bool, prog string, files []string) {
	var operands []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-i" || a == "--include":
			if i+1 < len(args) && args[i+1] == "inplace" {
				inPlace = true
			}
			i++
		case a == "-f" || a == "--file":
			prog = "system(" // program text unknown: treat as unsafe
			i++
		case a == "-F" || a == "-v":
			i++
		case strings.HasPrefix(a, "-F") || strings.HasPrefix(a, "-v") || strings.HasPrefix(a, "--"):
		case a == "-":
			operands = append(operands, a)
		case len(a) > 1 && a[0] == '-':
		default:
			operands = append(operands, a)
		}
	}
	if prog == "" && len(operands) > 0 {
		prog, operands = operands[0], operands[1:]
	}
	for _, o := range operands {
		if !strings.Contains(o, "=") {
			files = append(files, o)
		}
	}
	return
}

// curlWrites reports whether curl writes a file. It reads the options as ruleCurl
// does, so a value joined to its option, as in -Da.txt, counts (#598).
func curlWrites(args []string) bool {
	o := curlOpts(args)
	if curlUnseen(args) != "" || slices.ContainsFunc(o.operands, curlURLList) || o.has("o", "O", "J", "D", "c", "K") {
		return true
	}
	return slices.ContainsFunc(args, func(a string) bool {
		for _, p := range []string{"--output", "--remote-name", "--dump-header", "--cookie-jar", "--trace", "--stderr", "--config"} {
			if strings.HasPrefix(a, p) {
				return true
			}
		}
		return false
	})
}

// ---- name tables ----

var unrecoverableNames = map[string]string{
	"kill": "ends processes; process state cannot be captured", "killall": "ends processes; process state cannot be captured",
	"pkill": "ends processes; process state cannot be captured", "skill": "ends processes; process state cannot be captured",
	"xkill":  "ends processes; process state cannot be captured",
	"umount": "changes what is mounted", "mount": "changes what is mounted", "fdisk": "changes the partition table",
	"parted": "changes the partition table", "mkswap": "changes a swap area", "swapoff": "changes swap", "swapon": "changes swap",
	"losetup": "changes loop devices", "cryptsetup": "changes encrypted volumes", "wipefs": "destroys filesystem signatures",
	"blkdiscard": "discards device contents", "lvremove": "removes a logical volume", "vgremove": "removes a volume group",
	"pvremove": "removes a physical volume", "reboot": "restarts the machine", "shutdown": "stops the machine",
	"poweroff": "stops the machine", "halt": "stops the machine", "init": "changes runlevel", "telinit": "changes runlevel",
	"useradd": "changes accounts", "userdel": "changes accounts", "usermod": "changes accounts", "groupadd": "changes accounts",
	"groupdel": "changes accounts", "groupmod": "changes accounts", "passwd": "changes accounts", "chpasswd": "changes accounts",
	"adduser": "changes accounts", "deluser": "changes accounts", "modprobe": "changes kernel modules",
	"insmod": "changes kernel modules", "rmmod": "changes kernel modules", "at": "schedules jobs", "atrm": "removes scheduled jobs",
	"wipe": "destroys content on purpose", "srm": "destroys content on purpose",
}

var interpreters = setOf(`python python2 python3 perl ruby node nodejs php lua Rscript julia tclsh expect pwsh deno bun osascript`)

type stateTool struct {
	ro  func(args []string) bool
	why string
}

func firstOperand(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

func operandAt(args []string, n int) string {
	i := 0
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if i == n {
			return a
		}
		i++
	}
	return ""
}

func roSub(subs ...string) func([]string) bool {
	set := setOf(strings.Join(subs, " "))
	return func(args []string) bool { return set[firstOperand(args)] }
}

func roSubOrFlag(flags []string, subs ...string) func([]string) bool {
	sub := roSub(subs...)
	return func(args []string) bool { return sub(args) || hasAny(args, flags...) }
}

const pkgWhy = "changes package or service state in a way that is not modelled"

var stateTools = map[string]stateTool{
	"apt":       {roSubOrFlag([]string{"-s", "--simulate", "--dry-run", "--just-print", "--no-act"}, "list", "search", "show", "policy", "depends", "rdepends", "showpkg", "madison", "changelog"), pkgWhy},
	"apt-get":   {roSubOrFlag([]string{"-s", "--simulate", "--dry-run", "--just-print", "--no-act"}, "check", "changelog"), pkgWhy},
	"aptitude":  {roSubOrFlag([]string{"-s", "--simulate"}, "search", "show", "why", "why-not"), pkgWhy},
	"apt-cache": {func([]string) bool { return true }, pkgWhy},
	"dpkg": {func(a []string) bool {
		return hasAny(a, "-l", "--list", "-L", "--listfiles", "-s", "--status", "-S", "--search", "-p", "--print-avail", "--get-selections", "--version", "-V", "--verify", "--audit", "-C")
	}, pkgWhy},
	"yum":    {roSub("list", "info", "search", "provides", "repolist", "check-update", "repoquery", "deplist", "history", "help"), pkgWhy},
	"dnf":    {roSub("list", "info", "search", "provides", "repolist", "check-update", "repoquery", "deplist", "history", "help"), pkgWhy},
	"zypper": {roSub("list-updates", "lu", "search", "se", "info", "if", "lr", "repos", "packages", "pa", "patches", "pch"), pkgWhy},
	"pacman": {func(a []string) bool {
		return len(a) > 0 && (strings.HasPrefix(a[0], "-Q") || a[0] == "-Ss" || a[0] == "-Si" || a[0] == "-Sl")
	}, pkgWhy},
	"snap":    {roSub("list", "info", "find", "version", "changes", "services"), pkgWhy},
	"flatpak": {roSub("list", "info", "search", "remotes", "history"), pkgWhy},
	"pip":     {roSub("list", "show", "freeze", "check", "search", "config", "index", "debug", "inspect", "help"), pkgWhy},
	"pip3":    {roSub("list", "show", "freeze", "check", "search", "config", "index", "debug", "inspect", "help"), pkgWhy},
	"npm":     {roSub("ls", "list", "view", "info", "outdated", "root", "prefix", "bin", "ping", "whoami", "explain", "why", "search", "help", "config"), pkgWhy},
	"yarn":    {roSub("list", "info", "why", "outdated", "help"), pkgWhy},
	"gem":     {roSub("list", "search", "info", "environment", "which", "contents", "dependency", "help"), pkgWhy},
	"cargo":   {roSub("search", "tree", "metadata", "version", "help", "locate-project"), pkgWhy},
	"brew":    {roSub("list", "info", "search", "outdated", "deps", "uses", "config", "doctor", "leaves", "--prefix", "--cellar"), pkgWhy},
	"systemctl": {roSubOrFlag([]string{"--version"}, "status", "is-active", "is-enabled", "is-failed", "is-system-running", "list-units",
		"list-unit-files", "list-timers", "list-sockets", "list-dependencies", "list-jobs", "show", "cat", "get-default", "help"), pkgWhy},
	"service": {func(a []string) bool { return hasAny(a, "--status-all") || (len(a) > 0 && a[len(a)-1] == "status") }, pkgWhy},
	"docker": {func(a []string) bool {
		f := firstOperand(a)
		if roSub("ps", "images", "inspect", "logs", "version", "info", "stats", "top", "port", "diff", "history", "search", "events")(a) {
			return true
		}
		switch f {
		case "image", "container", "volume", "network", "system":
			return setOf("ls list inspect history df")[operandAt(a, 1)]
		}
		return false
	}, pkgWhy},
	"kubectl": {roSub("get", "describe", "logs", "version", "top", "explain", "api-resources", "api-versions", "cluster-info"), pkgWhy},
	"journalctl": {func(a []string) bool {
		return !hasPrefixAny(a, "--vacuum", "--rotate", "--flush", "--sync", "--relinquish-var", "--setup-keys")
	}, pkgWhy},
	"crontab": {func(a []string) bool { return hasAny(a, "-l") }, "changes scheduled jobs"},
	"ip": {func(a []string) bool {
		for _, w := range a {
			switch w {
			case "add", "del", "delete", "set", "flush", "replace", "change", "append", "up", "down":
				return false
			}
		}
		return true
	}, "changes network state"},
	"ifconfig":  {func(a []string) bool { return len(parseOpts(a, "").operands) <= 1 }, "changes network state"},
	"ufw":       {roSub("status", "version", "show"), "changes the firewall"},
	"iptables":  {func(a []string) bool { return hasAny(a, "-L", "-S", "--list", "--list-rules") }, "changes the firewall"},
	"ip6tables": {func(a []string) bool { return hasAny(a, "-L", "-S", "--list", "--list-rules") }, "changes the firewall"},
	"nft":       {roSub("list"), "changes the firewall"},
	"sysctl": {func(a []string) bool {
		for _, w := range a {
			if strings.Contains(w, "=") || w == "-w" || w == "-p" || w == "--write" || w == "--load" {
				return false
			}
		}
		return true
	}, "changes kernel parameters"},
}

func hasPrefixAny(args []string, prefixes ...string) bool {
	for _, a := range args {
		for _, p := range prefixes {
			if strings.HasPrefix(a, p) {
				return true
			}
		}
	}
	return false
}

func (st *state) stateTool(c *call, t stateTool) {
	if c.aerr == nil && t.ro(c.args) {
		return
	}
	switch c.name {
	case "apt", "apt-get":
		st.aptTool(c, c.name)
	case "dpkg":
		st.dpkgTool(c)
	case "systemctl":
		st.systemctlTool(c)
	case "service":
		st.serviceTool(c)
	default:
		st.unrec(c, t.why)
	}
}

// ---- mutating rules ----

type rule func(st *state, c *call)

var rules map[string]rule

func init() {
	rules = map[string]rule{
		"rm": ruleRm, "unlink": ruleRm, "rmdir": ruleRmdir, "mv": ruleMv, "cp": ruleCp, "install": ruleInstall,
		"ln": ruleLn, "mkdir": ruleMkdir, "touch": ruleTouch, "chmod": ruleChmod, "chown": ruleChown, "chgrp": ruleChown,
		"sed": ruleSed, "awk": ruleAwk, "gawk": ruleAwk, "mawk": ruleAwk, "nawk": ruleAwk, "truncate": ruleTruncate,
		"tee": ruleTee, "dd": ruleDd, "shred": ruleShred, "sort": ruleSort, "uniq": ruleUniq,
		"gzip": ruleCompress, "gunzip": ruleCompress, "bzip2": ruleCompress, "bunzip2": ruleCompress, "xz": ruleCompress,
		"unxz": ruleCompress, "zstd": ruleCompress, "unzstd": ruleCompress,
		"curl": ruleCurl, "wget": ruleWget, "tar": ruleTar, "unzip": ruleUnzip, "zip": ruleZip, "rsync": ruleRsync, "git": ruleGit,
		"rename": ruleRename, "prename": ruleRename,
	}
}

func (st *state) needArgs(c *call) bool {
	if c.aerr != nil {
		st.unresolved(c, "arguments could not be determined: "+c.aerr.Error())
		return false
	}
	return true
}

func isSystemTop(p string) bool { return p == "/" || filepath.Dir(p) == "/" }

func ruleRm(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := parseOpts(c.args, "")
	// GNU rm takes any unique prefix of --recursive.
	rec := o.has("r", "R", "recursive") || hasLong(c.args, "recursive")
	// -d / --dir removes an empty folder; "--d" and "--di" are abbreviations of
	// it, and no other rm option starts with "d" (#505).
	dirs := o.has("d", "di", "dir")
	asks := rmAsksFirst(o)
	for _, op := range o.operands {
		p := c.abs(op)
		if rec && strings.HasSuffix(op, "/") && (st.isLink(p) || isDiskLink(p)) {
			// "rm -r L/" with L a link to a folder removes what the link leads to,
			// not the link, so what is lost is the target's contents, which are
			// recorded under the link's name here (#397). This runs before the
			// existence check, which reports gone a link the line repoints with
			// "ln -f".
			st.askLink()
		}
		fi, ok := st.lstat(p)
		if ok && fi.IsDir() && !rec && dirs {
			st.removeEmptyDir(c, op, p)
			continue
		}
		if !ok || (fi.IsDir() && !rec) {
			continue
		}
		if rec && isSystemTop(p) {
			st.unrec(c, "removes a top-level system directory "+p)
			continue
		}
		st.add(c, Effect{Kind: Remove, Path: p})
		if asks {
			st.virt.declinable[canonSpelling(p)] = true
		}
	}
}

// rmAsksFirst reports whether rm prompts before removing: the last of -i, -I,
// --interactive and -f decides, and GNU rm takes any unique prefix of the long
// forms. -I prompts only for some removals; it counts whenever it is given.
func rmAsksFirst(o optSet) bool {
	asks := false
	for _, k := range o.order {
		switch {
		case k == "f" || (len(k) > 1 && strings.HasPrefix("force", k)):
			asks = false
		case k == "i" || k == "I" || (len(k) > 1 && strings.HasPrefix("interactive", k)):
			v := o.flags[k]
			asks = v != "never" && v != "no" && v != "none"
		}
	}
	return asks
}

// isDiskLink reports whether p, as it stands on disk, is a symbolic link.
func isDiskLink(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

// longOptionAbbreviates reports whether the line gives a long option that getopt
// would read as name: the name itself or any prefix of it, such as --parent.
func longOptionAbbreviates(o optSet, name string) bool {
	for k := range o.flags {
		if len(k) > 1 && strings.HasPrefix(name, k) {
			return true
		}
	}
	return false
}

func ruleRmdir(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := parseOpts(c.args, "")
	if o.has("p") || longOptionAbbreviates(o, "parents") {
		// It removes each parent that becomes empty too, which is never recorded.
		st.unresolved(c, "removes the parents of each directory too, which is not followed")
		return
	}
	for _, op := range o.operands {
		p := c.abs(op)
		if fi, ok := st.lstat(p); ok && fi.IsDir() {
			empty, sure := st.emptyByNow(p)
			switch {
			case !sure:
				st.unresolved(c, "removes a directory whose contents an earlier part of the line changes or the disk does not show, so whether it is empty is not known beforehand")
				return
			case empty:
				if _, made := st.virt.madeAt(p); made {
					st.virt.madeThenRemoved = true
				}
				st.add(c, Effect{Kind: Remove, Path: p})
			}
		}
	}
}

// removeEmptyDir is rm -d on a folder: it removes the folder when it is empty and
// fails when it is not. A folder that cannot be read may be empty, and a folder
// that holds something now may have been emptied earlier in the line, which this
// check cannot see, so both ask (#505).
func (st *state) removeEmptyDir(c *call, op, p string) {
	ents, err := os.ReadDir(p)
	if err != nil {
		st.unresolved(c, "cannot tell whether "+op+" is empty: it cannot be read")
		return
	}
	if len(ents) > 0 {
		st.unresolved(c, "rm -d "+op+": the folder is not empty now, and the line may empty it first")
		return
	}
	st.add(c, Effect{Kind: Remove, Path: p})
}

// intoAnUnrunFolder asks about a command whose last operand names a folder that an
// earlier part of the line creates only on a condition. With the folder there, the
// command puts its source inside it; without, its source takes the name, and undo,
// removing the folder it thinks the line made, would take the person's files (#604).
// With two or more sources, or -t, the command fails instead where the folder is
// missing. So does a destination ending in "/", unless dirCanTakeIt: mv renames a
// folder onto such a name.
func (st *state) intoAnUnrunFolder(c *call, o optSet, dest string, dirCanTakeIt bool) bool {
	if len(o.operands) != 2 || !st.virt.unrun[canonSpelling(dest)] {
		return false
	}
	if _, has := o.val("t", "target-directory"); has {
		return false
	}
	if strings.HasSuffix(o.operands[1], "/") && !dirCanTakeIt {
		return false
	}
	st.unresolved(c, "the folder it names is created only if an earlier condition holds, so whether the source goes inside it or takes its name is not known beforehand")
	return true
}

// destFor works out, for mv, cp, and ln, where each source lands.
func (st *state) destFor(c *call, ops []string, o optSet) (srcs []string, dest string, destIsDir bool, ok bool) {
	if t, has := o.val("t", "target-directory"); has {
		dest, srcs = c.abs(t), ops
	} else {
		if len(ops) < 2 {
			return nil, "", false, false
		}
		dest, srcs = c.abs(ops[len(ops)-1]), ops[:len(ops)-1]
	}
	if st.isDir(dest) && !o.has("T", "no-target-directory") {
		destIsDir = true
	}
	return srcs, dest, destIsDir, true
}

func ruleMv(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	if !st.fullLongOpts(c, mvLongOpts) {
		return
	}
	o := parseOpts(c.args, "tS", "target-directory", "suffix")
	st.asksBackup(c, o)
	st.askRefusal(c, "mv", o)
	srcs, dest, destIsDir, ok := st.destFor(c, o.operands, o)
	if !ok {
		return
	}
	// Of -n, -f and -i, mv takes the last one given.
	last := o.lastOf("n", "no-clobber", "f", "force", "i", "interactive")
	noClobber := last == "n" || last == "no-clobber"
	for _, s := range srcs {
		sp := c.abs(s)
		sfi, ok := st.lstat(sp)
		if !ok {
			continue
		}
		if sfi.IsDir() {
			if _, err := os.Lstat(sp); err != nil {
				st.virt.movedUnseen = true
			}
		}
		if destIsDir && st.intoAnUnrunFolder(c, o, dest, sfi.IsDir()) {
			return
		}
		target := dest
		if destIsDir || len(srcs) > 1 {
			target = filepath.Join(dest, filepath.Base(sp))
		}
		if target == sp {
			continue
		}
		if st.moveOntoALinePath(sp, target) {
			st.unresolved(c, "moves onto a path that an earlier move of the line wrote or vacated, so what undo must put back cannot be told apart by name")
			return
		}
		if _, exists := st.lstat(target); exists {
			if noClobber {
				st.askRemade(c, target)
				continue
			}
			if mvMaySkip(o) {
				// A skipped move exits 0 and leaves the source where it was, so
				// recording it as moved would leave a later write to it unsaved.
				st.unresolved(c, "mv may skip this move (-u or --update), so whether the source stays cannot be told beforehand")
				return
			}
			if tfi, _ := st.lstat(target); tfi.IsDir() {
				if _, made := st.virt.madeAt(target); made || st.virt.movedFrom[canonSpelling(target)] != "" {
					// An earlier part of the line put something there, so whether the
					// folder is empty enough to be replaced cannot be told now.
					st.unresolved(c, "moves onto a directory an earlier part of the line filled")
					return
				}
				// mv -T onto an existing directory replaces it, and only an empty one
				// can be replaced. A content capture skips a directory, so the folder
				// is trashed: undo puts the empty folder back after the move.
				st.add(c, Effect{Kind: Remove, Path: target})
				// The source then stands at the target, as it does for a name that was
				// free, so a later part of the line finds something there.
				st.add(c, Effect{Kind: Create, Path: target, Dir: true})
			} else {
				st.add(c, Effect{Kind: Write, Path: target})
			}
			if bp, ok := backupPath(o, target); ok {
				st.createOrOverwrite(c, bp)
			}
		} else {
			st.add(c, Effect{Kind: Create, Path: target, Dir: sfi.IsDir()})
		}
		st.add(c, Effect{Kind: Remove, Path: sp, MovedTo: target})
		st.moveLinks(sp, target, sfi.Mode()&fs.ModeSymlink != 0)
	}
}

// mvMaySkip reports whether mv may leave a source in place because of the last
// update option given. Only --update=all moves over every target.
func mvMaySkip(o optSet) bool {
	switch o.lastOf("u", "update") {
	case "u":
		return true
	case "update":
		return o.flags["update"] != "all"
	}
	return false
}

// moveLinks follows the links an earlier part of the line made when it moves sp to
// target: sp itself, if it is a link (isSym says so for one on disk), and every link
// below it.
func (st *state) moveLinks(sp, target string, isSym bool) {
	from, to := linkKey(sp), linkKey(target)
	for k := range st.virt.links {
		if strings.HasPrefix(k, from+"/") {
			st.virt.links[to+strings.TrimPrefix(k, from)] = true
		}
	}
	// A link on disk inside a moved directory is no longer reached by the new path,
	// which does not exist yet, so it is recorded like one the line made.
	count := 0
	_ = filepath.WalkDir(sp, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if count++; count > st.a.MaxItems {
			st.virt.links[to] = true // too many to list: anything below is doubted
			return filepath.SkipAll
		}
		if d.Type()&fs.ModeSymlink != 0 && p != sp {
			rel, _ := filepath.Rel(sp, p)
			st.virt.links[filepath.Join(to, rel)] = true
		}
		return nil
	})
	if isSym || st.virt.links[from] {
		st.virt.links[to] = true
	}
}

// copyInto lists what copying sp to target does. named is for an operand written with
// a trailing "/" or as "dir/.": cp treats it as the directory a symlink names, where
// "dir" alone is copied as a link.
func (st *state) copyInto(c *call, sp, target string, o optSet, named bool) {
	fi, ok := st.lstat(sp)
	if !ok {
		return
	}
	// A copy is a link to its source for cp -s and -l. A source that is a link is
	// copied as a link by a recursive copy and by -P and -d, and followed by -L and by
	// a plain cp; one inside a copied directory is followed only by -L.
	linked := o.has("s", "symbolic-link", "l", "link")
	asLink := !o.has("L", "dereference")
	// Of -n and -i, cp takes the last one given; its -f does not override -n.
	last := o.lastOf("n", "no-clobber", "i", "interactive")
	noClobber := last == "n" || last == "no-clobber"
	put := func(dst string, srcIsLink bool) {
		existed := false
		if _, exists := st.lstat(dst); exists {
			existed = true
			if noClobber {
				st.askRemade(c, dst)
			} else {
				st.add(c, Effect{Kind: Write, Path: dst})
			}
		} else {
			st.add(c, Effect{Kind: Create, Path: dst})
		}
		if (linked || srcIsLink && asLink) && !(existed && noClobber) {
			st.markLink(dst)
		}
	}
	srcLinks := fi.Mode()&fs.ModeSymlink != 0 || st.isLink(sp)
	// root is the directory that is read: sp, or the directory a followed link leads to.
	root := sp
	followAll := o.has("L", "dereference")
	if fi.Mode()&fs.ModeSymlink != 0 && (named || followAll || o.has("H")) {
		// -L (and -H, for a name on the command line) copies what a link points at, so
		// a link to a folder is a folder copy, not one link. So does a name ending in
		// "/" or "/.".
		if !named && o.has("P", "a", "d", "archive", "no-dereference") {
			st.unresolved(c, "-L or -H together with an option that does not follow links: the last one decides")
			return
		}
		real, rfi, why := st.followLink(sp)
		if why != "" {
			st.unresolved(c, why)
			return
		}
		if !rfi.IsDir() {
			if !followAll && !o.has("H") {
				st.unresolved(c, "a trailing slash on a symlink to a file, which cp refuses")
				return
			}
			put(target, false)
			return
		}
		fi, root = rfi, real
	}
	recursive := o.has("r", "R", "a", "recursive", "archive")
	if !fi.IsDir() {
		if _, made := st.virt.madeAt(sp); made && recursive && (followAll || o.has("H")) {
			// A path the line made may be a link, which the overlay does not tell
			// apart, and these options copy the folder behind it (#418).
			st.unresolved(c, "copies through a path the line made, which may be a link to a directory")
			return
		}
		put(target, srcLinks && o.has("r", "R", "a", "P", "d", "recursive", "archive", "no-dereference"))
		return
	}
	if !recursive {
		return
	}
	if st.isLink(target) || st.throughLink(target) {
		st.unresolved(c, "the destination is, or is under, a symlink an earlier part of the line made, so where cp writes cannot be listed beforehand")
		return
	}
	// A destination that is a symlink to a directory is the directory: cp copies
	// into it, and an archive copy gives that directory the source's mode and owner.
	// One that leads anywhere else is not modelled.
	if isDiskLink(target) {
		if !st.isDir(target) {
			st.unresolved(c, "the destination is a symlink that does not lead to a directory")
			return
		}
		real, _, why := st.followLink(target)
		if why != "" {
			st.unresolved(c, "the destination is a "+why)
			return
		}
		st.virt.through[filepath.Clean(target)] = true
		target = real
	}
	if target == sp || strings.HasPrefix(target, sp+"/") || target == root || strings.HasPrefix(target, root+"/") || st.sameOrInside(target, root) {
		// cp refuses a copy into the directory it copies, but only after copying
		// the entries it reached first, which cannot be listed beforehand.
		st.unrec(c, "copies a directory into itself")
		return
	}
	if st.copyReadsChangedTree(c, false, followAll, root) {
		return
	}
	count := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if followAll && d.Type()&fs.ModeSymlink != 0 {
			if tfi, err := os.Stat(p); err != nil || tfi.IsDir() {
				// The folder behind the link is copied too, and not listed here. A
				// link that leads nowhere now may lead to one by the time cp runs.
				st.unresolved(c, "-L meets a link inside the tree to a folder or to nothing, and what it copies is not listed here")
				return filepath.SkipAll
			}
		}
		if count++; count > st.a.MaxItems {
			st.unresolved(c, errTooManyItems.Error())
			return filepath.SkipAll
		}
		rel, _ := filepath.Rel(root, p)
		dst := filepath.Join(target, rel)
		if d.IsDir() {
			if _, exists := st.lstat(dst); !exists {
				st.add(c, Effect{Kind: Create, Path: dst, Dir: true})
			} else if o.has("a", "p", "archive", "preserve") {
				// An existing directory takes the source's mode and owner.
				st.add(c, Effect{Kind: Meta, Path: dst})
			}
			return nil
		}
		put(dst, d.Type()&fs.ModeSymlink != 0)
		return nil
	})
}

// followLink resolves the symlink at p to what it leads to. why is set, and the rest
// is not, when it cannot be relied on: the link leads nowhere or in a loop, or an
// earlier part of the line removed, moved or made it, what it leads to, or what is
// above either (the disk still shows what was there before the line).
func (st *state) followLink(p string) (real string, fi fs.FileInfo, why string) {
	if st.removesAround(p) || st.lineMade(p) || st.isLink(p) || st.throughLink(p) {
		return "", nil, "symlink that an earlier part of the line removes, moves or makes, or whose target it removes or moves, so what it leads to cannot be listed beforehand"
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", nil, "symlink that leads nowhere or in a loop"
	}
	fi, err = os.Stat(real)
	if err != nil {
		return "", nil, "symlink that leads nowhere or in a loop"
	}
	return real, fi, ""
}

// lineMade reports whether an earlier part of the line created p.
func (st *state) lineMade(p string) bool {
	_, made := st.virt.madeAt(p)
	return made
}

// sameOrInside reports whether the directory a is, or is inside, the directory b,
// with symlinks resolved, so a copy into itself is seen through a link.
func (st *state) sameOrInside(a, b string) bool {
	ra, rb := resolvedPath(a), resolvedPath(b)
	return ra == rb || strings.HasPrefix(ra, rb+"/")
}

// copyReadsChangedTree refuses to resolve a copy whose source an earlier part of the
// line changed in a way the copy's listing would miss. The copy is listed from the
// disk as it is now, so a path the line created or moved in under the source by then
// (rsync -ur a b && rsync -ur b a copies back the b/a the first step made, round 7's
// N024) would be created unlisted and left behind by undo. For cp that is the only
// way: a write or removal under the source adds no path, and the copy lists a path
// for nothing. byContent is for a tool that chooses what to transfer by comparing
// size, time or presence (rsync's quick check, -u, --delete): then a write, a
// removal or a touch under the source also changes what it does, and what it would
// overwrite or delete unlisted is lost, not just left behind. follows is for a copy
// that follows symlinks inside the tree, which can lead anywhere, so any change the
// line made anywhere counts. It reports whether it refused.
func (st *state) copyReadsChangedTree(c *call, byContent, follows bool, roots ...string) bool {
	if follows {
		roots = []string{"/"}
	}
	added, changed := st.changesUnder(roots)
	switch {
	case added:
		st.unresolved(c, "an earlier part of the line adds to the tree it copies, so what it copies cannot be listed beforehand")
	case byContent && changed:
		st.unresolved(c, "an earlier part of the line changes the tree it copies, so what it transfers cannot be listed beforehand")
	default:
		st.an.reads = append(st.an.reads, copyRead{c: c, roots: roots, byContent: byContent})
		return false
	}
	return true
}

func ruleCp(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	if !st.fullLongOpts(c, cpLongOpts) {
		return
	}
	o := parseOpts(c.args, "tS", "target-directory", "suffix")
	st.asksBackup(c, o)
	st.askRefusal(c, "cp", o)
	srcs, dest, destIsDir, ok := st.destFor(c, o.operands, o)
	if !ok {
		return
	}
	for _, s := range srcs {
		sp := c.abs(s)
		// A link made at the folder's own name is written through later.
		if fi, ok := st.lstat(sp); destIsDir && ok &&
			(o.has("s", "symbolic-link", "l", "link") || fi.Mode()&fs.ModeSymlink != 0 && !o.has("L", "dereference")) &&
			st.intoAnUnrunFolder(c, o, dest, false) {
			return
		}
		target := dest
		// A source naming a directory's contents (dir/. or .) is copied into the
		// destination itself, not into a subdirectory named after it.
		contents := filepath.Base(s) == "." // Base keeps a final "." and drops trailing slashes
		if (destIsDir || len(srcs) > 1) && !contents {
			target = filepath.Join(dest, filepath.Base(sp))
		}
		if o.has("parents") {
			// The whole source path is recreated under the destination directory.
			target = filepath.Join(dest, strings.TrimLeft(filepath.Clean(s), "/"))
			var missing []string
			for d := filepath.Dir(target); d != dest && strings.HasPrefix(d, dest+"/"); d = filepath.Dir(d) {
				if _, exists := st.lstat(d); !exists {
					missing = append([]string{d}, missing...)
				}
			}
			for _, d := range missing {
				st.add(c, Effect{Kind: Create, Path: d, Dir: true})
			}
		}
		if bp, ok := backupPath(o, target); ok {
			if _, exists := st.lstat(target); exists {
				st.createOrOverwrite(c, bp)
			}
		}
		// cp follows a symlink source named with a trailing "/" or as "dir/.".
		named := strings.HasSuffix(s, "/") || filepath.Base(s) == "."
		if (named || o.has("H", "L", "dereference")) && (st.isLink(sp) || st.throughLink(sp)) {
			st.unresolved(c, "cp reads a symlink an earlier part of the line made, so what it leads to cannot be listed beforehand")
			return
		}
		st.copyInto(c, sp, target, o, named)
	}
}

func ruleInstall(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	if !st.fullLongOpts(c, installLongOpts) {
		return
	}
	o := parseOpts(c.args, "mgotS", "mode", "owner", "group", "target-directory", "suffix")
	st.asksBackup(c, o)
	st.askRefusal(c, "install", o)
	if o.has("d", "directory") {
		for _, op := range o.operands {
			if _, ok := st.lstat(c.abs(op)); !ok {
				st.add(c, Effect{Kind: Create, Path: c.abs(op), Dir: true})
			}
		}
		return
	}
	srcs, dest, destIsDir, ok := st.destFor(c, o.operands, o)
	if !ok {
		return
	}
	for _, s := range srcs {
		sp := c.abs(s)
		target := dest
		if destIsDir || len(srcs) > 1 {
			target = filepath.Join(dest, filepath.Base(sp))
		}
		if bp, ok := backupPath(o, target); ok {
			if _, exists := st.lstat(target); exists {
				st.createOrOverwrite(c, bp)
			}
		}
		st.copyInto(c, sp, target, o, false)
	}
}

// lnNamesLast reports whether ln takes its last operand as the link's own name even
// where that leads to a folder. -T always does; -n does when the name is a link, which
// would otherwise be entered. A folder itself is entered either way under -n. A name
// ending in "/" or "/." names the folder the link leads to, so -n has no link to treat
// as a file there.
func (st *state) lnNamesLast(o optSet, raw, last string) bool {
	if o.has("T", "no-target-directory") {
		return true
	}
	if !o.has("n", "no-dereference") || strings.HasSuffix(raw, "/") || filepath.Base(raw) == "." {
		return false
	}
	// A link this line made is not on the disk, so the overlay knows it.
	fi, ok := st.lstat(last)
	return st.isLink(last) || ok && fi.Mode()&fs.ModeSymlink != 0
}

func ruleLn(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	if !st.fullLongOpts(c, lnLongOpts) {
		return
	}
	o := parseOpts(c.args, "tS", "target-directory", "suffix")
	st.asksBackup(c, o)
	st.askRefusal(c, "ln", o)
	ops := o.operands
	if len(ops) == 0 {
		return
	}
	var links []string
	if t, has := o.val("t", "target-directory"); has {
		for _, op := range ops {
			links = append(links, filepath.Join(c.abs(t), filepath.Base(op)))
		}
	} else if len(ops) == 1 {
		links = []string{filepath.Join(c.sc.wd, filepath.Base(ops[0]))}
	} else {
		last := c.abs(ops[len(ops)-1])
		named := st.lnNamesLast(o, ops[len(ops)-1], last)
		if !named && st.isDir(last) {
			if st.intoAnUnrunFolder(c, o, last, false) {
				return
			}
			for _, op := range ops[:len(ops)-1] {
				links = append(links, filepath.Join(last, filepath.Base(op)))
			}
		} else {
			links = []string{last}
		}
	}
	for _, l := range links {
		if fi, exists := st.lstat(l); exists {
			// -f replaces the name, and so does -i when the answer is yes, and a backup
			// option, which moves the old file to the backup's name first.
			bp, backs := backupPath(o, l)
			if backs && !fi.IsDir() {
				st.createOrOverwrite(c, bp)
			}
			if backs || o.has("f", "force", "i", "interactive") {
				// The link replaces the file with a different inode. Writing the old bytes
				// back through the new link would corrupt what it points at, so the old
				// file is captured whole (a hardlink to its inode) and put back by rename.
				st.add(c, Effect{Kind: Remove, Path: l})
				if !fi.IsDir() { // ln never replaces a folder
					// The new link stands at the name, so a later part of the line can
					// move or copy it. A link the line made there before is gone, which
					// is why its mark is cleared before the name is made again.
					delete(st.virt.links, linkKey(l))
					st.add(c, Effect{Kind: Create, Path: l})
				}
				st.markLink(l)
			} else {
				st.askRemade(c, l)
			}
			continue
		}
		st.add(c, Effect{Kind: Create, Path: l})
		st.markLink(l) // symbolic or hard: a write through it lands on what it reaches
	}
}

func ruleMkdir(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := parseOpts(c.args, "m", "mode")
	mayFail := mkdirMayFail(o)
	st.askRefusal(c, "mkdir", o)
	for _, op := range o.operands {
		p := c.abs(op)
		// A mkdir that fails makes nothing, and a later move onto the name then
		// takes it, as after a mkdir that never ran (#604).
		_, parent := st.lstat(filepath.Dir(p))
		fails := mayFail || !parent && !o.has("p", "parents")
		var missing []string
		for q := p; ; q = filepath.Dir(q) {
			if _, ok := st.lstat(q); ok || q == "/" || q == "." {
				break
			}
			missing = append(missing, q)
			if !o.has("p", "parents") {
				break
			}
		}
		if len(missing) == 0 {
			st.askRemade(c, p)
		}
		for i := len(missing) - 1; i >= 0; i-- {
			st.add(c, Effect{Kind: Create, Path: missing[i], Dir: true})
			if fails {
				st.virt.unrun[canonSpelling(missing[i])] = true
			}
			if _, made := st.virt.madeAt(missing[i]); made {
				st.virt.madeEmpty[canonSpelling(missing[i])] = true
			}
		}
	}
}

// mkdirMode is a mode mkdir -m takes: octal, or symbolic clauses.
var mkdirMode = regexp.MustCompile(`^([0-7]{1,4}|[ugoa]*([-+=]([rwxXst]*|[ugo]))+(,[ugoa]*([-+=]([rwxXst]*|[ugo]))+)*)$`)

// mkdirMayFail reports whether a mkdir with these options may make nothing: it stops
// at an option or a mode it does not take, and --help and --version only print.
func mkdirMayFail(o optSet) bool {
	for _, n := range o.order {
		switch n {
		case "p", "parents", "v", "verbose", "Z", "context", "m", "mode":
		default:
			return true
		}
	}
	k := o.lastOf("m", "mode")
	return k != "" && !mkdirMode.MatchString(o.flags[k])
}

func ruleTouch(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := parseOpts(c.args, "dtrD", "date", "reference")
	for _, op := range o.operands {
		p := c.abs(op)
		if st.isLink(p) {
			// touch sets the times of what the link reaches.
			st.askLink()
		} else if st.exists(p) {
			st.askRemade(c, p)
			st.touch(p)
		} else if !o.has("c", "no-create") {
			st.add(c, Effect{Kind: Create, Path: p})
		}
	}
}

var chmodFlag = regexp.MustCompile(`^-[RfvcHLP]+$`)

var octalMode = regexp.MustCompile(`^[0-7]{3,4}$`)

func ruleChmod(st *state, c *call) { metaRule(st, c, false) }
func ruleChown(st *state, c *call) { metaRule(st, c, true) }

func metaRule(st *state, c *call, owner bool) {
	if !st.needArgs(c) {
		return
	}
	rec, follow := false, false
	var rest []string
	for i, a := range c.args {
		switch {
		case a == "--":
			rest = append(rest, c.args[i+1:]...)
			i = len(c.args)
		case len(a) > 2 && strings.HasPrefix("--recursive", strings.SplitN(a, "=", 2)[0]):
			rec = true // any unique prefix of --recursive
		case strings.HasPrefix(a, "--") && !strings.HasPrefix(a, "--reference"):
		case chmodFlag.MatchString(a):
			if strings.ContainsAny(a, "R") {
				rec = true
			}
			if strings.ContainsAny(a, "LH") {
				follow = true
			}
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) < 2 {
		return
	}
	// An octal mode equal to the file's current permission bits changes nothing.
	unchanged := func(q string) bool {
		if owner || !octalMode.MatchString(rest[0]) {
			return false
		}
		fi, err := os.Lstat(q)
		if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
			return false
		}
		want, _ := strconv.ParseUint(rest[0], 8, 32)
		return uint64(fi.Mode().Perm()) == want&0o777 && want <= 0o777
	}
	for _, op := range rest[1:] { // rest[0] is the mode or owner
		p := c.abs(op)
		if rec && (st.isLink(p) || st.throughLink(p) || (follow && st.linkUnder(p)) ||
			(strings.HasSuffix(op, "/") && isDiskLink(p))) {
			// The walk below reads the disk, where a link the line made does not exist
			// yet, so it would see nothing and record nothing. This runs before the
			// existence check, which reports gone a link the line repoints.
			st.askLink()
			continue
		}
		if _, ok := st.lstat(p); !ok {
			continue
		}
		if !rec {
			if !unchanged(p) {
				st.add(c, Effect{Kind: Meta, Path: p})
			}
			continue
		}
		count := 0
		root := p
		if disk, moved := st.diskTree(p); moved {
			// A folder the line moved is listed where its data is on disk, and what
			// changes is recorded at the moved name, which add maps back (#478).
			root = disk
		}
		_ = filepath.WalkDir(root, func(q string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if count++; count > st.a.MaxItems {
				st.unresolved(c, errTooManyItems.Error())
				return filepath.SkipAll
			}
			vq := q
			if root != p {
				rel, _ := filepath.Rel(root, q)
				vq = filepath.Join(p, rel)
				if !st.exists(vq) {
					return nil // the line removed it since the move
				}
			}
			if !unchanged(q) {
				st.add(c, Effect{Kind: Meta, Path: vq})
			}
			return nil
		})
	}
}

func ruleSed(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	in, writes, files := sedInfo(c.args)
	if writes && !in {
		st.opaque(c, "the sed script writes files or runs commands")
		return
	}
	if !in {
		return
	}
	if writes {
		// -i changes where the output goes, not what the script may do: w writes
		// another file and e runs a command. The files edited are still saved.
		st.issue(IssueUnfollowed, c.src, "the sed script writes files or runs commands, beside the file it edits")
	}
	suffix := sedBackupSuffix(c.args)
	if strings.ContainsAny(suffix, "*/") {
		st.unresolved(c, "the sed backup suffix names a pattern or another directory")
		return
	}
	for _, f := range files {
		if p := c.abs(f); st.exists(p) {
			st.add(c, Effect{Kind: Write, Path: p})
			if suffix != "" {
				st.createOrOverwrite(c, p+suffix)
			}
		}
	}
}

// sedBackupSuffix is the suffix sed -i.SUF or --in-place=SUF appends to make a backup copy,
// or "" when it makes none.
func sedBackupSuffix(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return ""
		case strings.HasPrefix(a, "--in-place="):
			return strings.TrimPrefix(a, "--in-place=")
		case strings.HasPrefix(a, "--"):
		case len(a) > 1 && a[0] == '-':
			cl := a[1:]
			for j := 0; j < len(cl); j++ {
				switch cl[j] {
				case 'i':
					return cl[j+1:]
				case 'e', 'f', 'l':
					j = len(cl)
				}
			}
		}
	}
	return ""
}

// createOrOverwrite records that a command leaves a file at p: a new one if nothing is there,
// otherwise an overwrite.
func (st *state) createOrOverwrite(c *call, p string) {
	if _, exists := st.lstat(p); exists {
		st.add(c, Effect{Kind: Write, Path: p})
	} else {
		st.add(c, Effect{Kind: Create, Path: p})
	}
}

// backupPath is where mv -b, cp -b and their kin put the copy of a destination they are about
// to replace, and whether they make one. GNU semantics: a simple suffix (~ unless -S), or
// numbered .~N~ names when asked for or when numbered backups already exist.
func backupPath(o optSet, dest string) (string, bool) {
	// -S and --suffix turn backups on by themselves (GNU cp and mv, checked).
	on := o.has("b", "backup", "S", "suffix")
	control, _ := o.lastValue("backup")
	suffix := "~"
	// cp and mv fall back to ~ for a suffix that is empty or holds a slash.
	if v, has := o.lastValue("S", "suffix"); has && v != "" && !strings.Contains(v, "/") {
		suffix = v
	}
	if !on {
		return "", false
	}
	numbered := func() string {
		max := 0
		entries, _ := os.ReadDir(filepath.Dir(dest))
		for _, e := range entries {
			var n int
			if _, err := fmt.Sscanf(e.Name(), filepath.Base(dest)+".~%d~", &n); err == nil && n > max {
				max = n
			}
		}
		return fmt.Sprintf("%s.~%d~", dest, max+1)
	}
	switch control {
	case "none", "off":
		return "", false
	case "numbered", "t":
		return numbered(), true
	case "simple", "never":
		return dest + suffix, true
	}
	// "existing" (the default): numbered if numbered backups are already there.
	entries, _ := os.ReadDir(filepath.Dir(dest))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(dest)+".~") {
			return numbered(), true
		}
	}
	return dest + suffix, true
}

func ruleAwk(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	in, prog, files := awkInfo(c.args)
	if !in {
		if awkUnsafe.MatchString(prog) || prog == "" {
			st.opaque(c, "the awk program writes files or runs commands")
		}
		return
	}
	for _, f := range files {
		if p := c.abs(f); st.exists(p) {
			st.add(c, Effect{Kind: Write, Path: p})
		}
	}
}

func (st *state) writeTo(c *call, p string) {
	if st.exists(p) {
		st.add(c, Effect{Kind: Write, Path: p})
	} else {
		st.add(c, Effect{Kind: Create, Path: p})
	}
}

func ruleTruncate(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := parseOpts(c.args, "sr", "size", "reference")
	for _, op := range o.operands {
		p := c.abs(op)
		if st.exists(p) || !o.has("c", "no-create") {
			st.writeTo(c, p)
		}
	}
}

func ruleTee(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	for _, op := range parseOpts(c.args, "").operands {
		if op == "-" || strings.HasPrefix(c.abs(op), "/dev/") {
			continue
		}
		st.writeTo(c, c.abs(op))
	}
}

func ruleDd(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	for _, a := range c.args {
		if !strings.HasPrefix(a, "of=") {
			continue
		}
		p := c.abs(strings.TrimPrefix(a, "of="))
		if strings.HasPrefix(p, "/dev/") {
			if !deviceOK(p) {
				st.unrec(c, "writes to a raw device "+p)
			}
			return
		}
		st.writeTo(c, p)
	}
}

func ruleShred(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	for _, op := range parseOpts(c.args, "nsS", "iterations", "size", "random-source").operands {
		if st.exists(c.abs(op)) {
			st.unrec(c, "shred destroys content on purpose")
			return
		}
	}
}

func ruleSort(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := parseOpts(c.args, "otkTSKt", "output", "temporary-directory", "key", "field-separator", "buffer-size")
	v, named := o.val("o", "output")
	if named {
		st.writeTo(c, c.abs(v))
	}
	// An abbreviated --output still writes, and --compress-program runs a program.
	if hasLong(c.args, "compress-program") || !named && hasLong(c.args, "output") {
		st.opaque(c, "sort is given an option that writes a file or runs a program")
	}
}

func ruleUniq(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := parseOpts(c.args, "fsw", "skip-fields", "skip-chars", "check-chars")
	if len(o.operands) >= 2 {
		st.writeTo(c, c.abs(o.operands[1]))
	}
}

// curlShortValues is every short option of curl that takes a value: the rest of its
// word, or the next word, is that value and not more options.
const curlShortValues = "oHdXAuUeCmrxyYzbwQKDcEFPhtT"

// curlLongValues is every long option of curl 8.14.1 that takes a value: those its
// option table (src/tool_getparam.c) marks as a string or a file. krb4 is in the
// table and not in `curl --help all`.
var curlLongValues = strings.Fields(`
	abstract-unix-socket alt-svc aws-sigv4 cacert capath cert cert-type ciphers config
	connect-timeout connect-to continue-at cookie cookie-jar create-file-mode crlfile
	curves data data-ascii data-binary data-raw data-urlencode delegation dns-interface
	dns-ipv4-addr dns-ipv6-addr dns-servers doh-url dump-header ech egd-file engine
	etag-compare etag-save expect100-timeout form form-string ftp-account
	ftp-alternative-to-user ftp-method ftp-port ftp-ssl-ccc-mode
	happy-eyeballs-timeout-ms haproxy-clientip header hostpubmd5 hostpubsha256 hsts
	interface ip-tos ipfs-gateway json keepalive-cnt keepalive-time key key-type krb krb4
	libcurl limit-rate local-port login-options mail-auth mail-from mail-rcpt
	max-filesize max-redirs max-time netrc-file noproxy oauth2-bearer output output-dir
	parallel-max pass pinnedpubkey preproxy proto proto-default proto-redir proxy
	proxy-cacert proxy-capath proxy-cert proxy-cert-type proxy-ciphers proxy-crlfile
	proxy-header proxy-key proxy-key-type proxy-pass proxy-pinnedpubkey
	proxy-service-name proxy-tls13-ciphers proxy-tlsauthtype proxy-tlspassword
	proxy-tlsuser proxy-user proxy1.0 pubkey quote random-file range rate referer
	request request-target resolve retry retry-delay retry-max-time sasl-authzid
	service-name sigalgs socks4 socks4a socks5 socks5-gssapi-service socks5-hostname
	speed-limit speed-time ssl-sessions stderr telnet-option tftp-blksize time-cond
	tls-max tls13-ciphers tlsauthtype tlspassword tlsuser trace trace-ascii trace-config
	unix-socket upload-file upload-flags url url-query user user-agent variable
	vlan-priority write-out`)

// curlLong is curlLongValues and the --expand- form of each, which takes a value
// too.
var curlLong = func() []string {
	all := slices.Clone(curlLongValues)
	for _, name := range curlLongValues {
		all = append(all, "expand-"+name)
	}
	return all
}()

// curlSends reports whether curl would send data or change state on the remote end:
// a method other than GET or HEAD, a request body, a form, an upload, or a command
// for the server.
func curlSends(args []string) bool {
	o := curlOpts(args)
	for _, m := range o.values("X", "request") {
		if m != "GET" && m != "HEAD" {
			return true
		}
	}
	if o.has("F", "form", "form-string", "T", "upload-file", "Q", "quote") {
		return true
	}
	if !o.has("d", "data", "data-ascii", "data-binary", "data-raw", "data-urlencode", "json") {
		return false
	}
	// -G puts the data in the URL of a GET. --no-get takes that back, and --next
	// starts a request -G does not reach.
	return !o.has("G", "get") || o.has("no-get", ":", "next")
}

// curlOpts reads curl's options. Every value is consumed, so one that looks like an
// option is not read as one: in --referer -G there is no -G (#599). The URLs are
// the operands, those given with --url among them.
func curlOpts(args []string) optSet {
	o := parseOpts(args, curlShortValues, curlLong...)
	o.operands = append(o.operands, o.values("url")...)
	return o
}

// curlGlob is what curl expands in a URL: a set in braces, or a range in brackets.
// An address in brackets, such as [::1], is not one.
var curlGlob = regexp.MustCompile(`\{|\[([0-9]+|[A-Za-z])-`)

// curlUnseen is why curl writes a file this line does not name, or "" when the
// options name every file it writes (#598). A list of URLs is told apart by
// curlURLList.
func curlUnseen(args []string) string {
	o := curlOpts(args)
	switch {
	case o.has("K", "config", "trace", "trace-ascii", "stderr"):
		return "curl writes to a file named in a config or trace option"
	case o.has("etag-save", "hsts", "alt-svc", "libcurl", "ssl-sessions"):
		return "curl writes a file named in a cache or code option"
	case o.has("remote-name-all", "J", "remote-header-name"):
		return "curl takes file names from the server or for every URL"
	case o.has(":", "next") && o.has("output-dir"):
		return "curl changes its output directory between requests"
	}
	for name := range o.flags {
		// --expand-* builds a value; --expect100-timeout only shares its first letters.
		if strings.HasPrefix(name, "exp") && name != "expect100-timeout" {
			return "curl builds a value from variables, which is not followed"
		}
	}
	for _, v := range o.values("w", "write-out") {
		if strings.HasPrefix(v, "@") || strings.Contains(v, "%output{") {
			return "curl -w writes to a file its format names"
		}
	}
	if o.has("O", "remote-name") && slices.ContainsFunc(o.operands, curlRewrittenPath) {
		return "curl rewrites this URL path before naming the file"
	}
	if o.has("g", "globoff") || !slices.ContainsFunc(o.operands, curlGlob.MatchString) {
		return ""
	}
	if o.has("O", "remote-name") || slices.ContainsFunc(o.values("o", "output"), func(v string) bool { return strings.Contains(v, "#") }) {
		return "curl names its files from a URL pattern"
	}
	return ""
}

// curlURLList reports whether curl reads URLs from a file or from standard input.
// Each one is then saved as -O saves it, with or without -O (#614).
func curlURLList(u string) bool { return strings.HasPrefix(u, "@") }

// curlRewrittenPath reports whether the last segment written in a URL may not be the
// name -O saves to (#598): curl first removes . and .. segments, plain or written as
// %2e, and takes a backslash for a slash.
func curlRewrittenPath(u string) bool {
	u, _, _ = strings.Cut(u, "?")
	u, _, _ = strings.Cut(u, "#")
	if _, rest, ok := strings.Cut(u, "://"); ok {
		u = rest
	}
	segments := strings.Split(strings.ReplaceAll(strings.ToLower(u), "%2e", "."), "/")
	if strings.Contains(u, `\`) {
		return true
	}
	return slices.ContainsFunc(segments[1:], func(s string) bool { return s == "." || s == ".." })
}

// curlRemoteName is the file -O saves a URL to. A URL with no file name in its
// path is saved as curl_response.
func curlRemoteName(u string) string {
	u, _, _ = strings.Cut(u, "?")
	u, _, _ = strings.Cut(u, "#")
	if _, rest, ok := strings.Cut(u, "://"); ok {
		u = rest
	}
	_, path, _ := strings.Cut(u, "/")
	switch base := filepath.Base(path); base {
	case ".", "..", "/":
		return "curl_response"
	default:
		return base
	}
}

func ruleCurl(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	// Unfollowed, not unrecoverable: the send asks either way, and the line's file
	// changes are still copied first (#635).
	if curlSends(c.args) {
		st.issue(IssueUnfollowed, c.src, curlSendsWhy)
	}
	o := curlOpts(c.args)
	write := func(p string) {
		if !deviceOK(p) {
			st.writeTo(c, p)
		}
	}
	// -o and -O files go under --output-dir, which curl joins even to an absolute name.
	saved := c.abs
	if v, ok := o.val("output-dir"); ok {
		dir := c.abs(v)
		saved = func(name string) string { return filepath.Join(dir, name) }
	}
	// Each -o belongs to one URL, so which of them is used depends on how many URLs
	// there are and on --next. Every one counts.
	for _, v := range o.values("o", "output") {
		if v != "-" {
			write(saved(v))
		}
	}
	if o.has("O", "remote-name") {
		for _, u := range o.operands {
			write(saved(curlRemoteName(u)))
		}
	}
	// % means stderr to -D. To -c it is the name of a file, and only - is stdout.
	for _, v := range o.values("D", "dump-header") {
		if v != "-" && v != "%" {
			write(c.abs(v))
		}
	}
	for _, v := range o.values("c", "cookie-jar") {
		if v != "-" {
			write(c.abs(v))
		}
	}
	if why := curlUnseen(c.args); why != "" {
		st.unresolved(c, why)
	}
	// Unfollowed, not unresolved: the files -o, -D and -c name are still written,
	// so they are still copied first (#614).
	if slices.ContainsFunc(o.operands, curlURLList) {
		st.issue(IssueUnfollowed, c.src, "curl reads URLs from a list and saves each under a name taken from it")
	}
}

func ruleWget(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := wgetOpts(c.args)
	files, unseen := wgetFiles(o)
	for _, f := range files {
		if p := c.abs(f); !deviceOK(p) {
			st.writeTo(c, p)
		}
	}
	if unseen != "" {
		st.unresolved(c, unseen)
	}
	if wgetShortened(o) {
		st.unresolved(c, "wget reads a shortened option that is not read here")
		return
	}
	// wget obeys the last -O and -P. Which one is last depends on reading every option
	// as wget does, so each value given counts (#558).
	// -k and --convert-file-only rewrite what was saved; with -K the file as fetched is
	// first kept under a .orig name, replacing what is there, under -O too.
	converts := o.has("k", "convert-links", "convert-file-only")
	if converts && o.has("K", "backup-converted") {
		st.unresolved(c, "wget -K keeps its copy under a .orig name and replaces a file there")
	}
	if outputs := o.values("O", "output-document"); len(outputs) > 0 {
		for _, v := range outputs {
			if v != "-" {
				st.writeTo(c, c.abs(v)) // -O is relative to the working directory, not -P
			}
		}
		return
	}
	if wgetSpiders(o) {
		return // saves none of what it fetches
	}
	if o.has("r", "recursive", "m", "mirror", "p", "page-requisites", "i", "input-file", "content-disposition", "trust-server-names") {
		st.unresolved(c, "wget takes its file names from the server or another file")
		return
	}
	// Under these the URL does not give the name saved to (#583): -x puts the file under
	// folders named from the URL, and -E adds a suffix for the type the server sends.
	// Both replace a file already there in forms that would otherwise save NAME.1.
	if o.has("x", "force-directories", "E", "adjust-extension", "html-extension") {
		st.unresolved(c, "wget -x and -E save under names other than the URL's")
		return
	}
	// These change the name too, or keep numbered copies over ones already there.
	if o.has("default-page", "restrict-file-names", "backups") || slices.ContainsFunc(o.operands, wgetHidesName) ||
		slices.ContainsFunc(o.operands, wgetCutsName) {
		st.unresolved(c, "wget saves under a name the line does not show")
		return
	}
	noClobber := o.has("nc", "no-clobber")
	if noClobber && o.has("delete-after") {
		st.unresolved(c, "wget --delete-after with -nc removes the file already there")
		return
	}
	// wget ignores -nc when it converts, and --no-clobber=off and --no-no-clobber take it back.
	noClobber = noClobber && !converts && o.flags["no-clobber"] == "" && !o.has("no-no-clobber")
	var dirs []string
	for _, v := range o.values("P", "directory-prefix") {
		dirs = append(dirs, c.abs(v))
	}
	if len(dirs) == 0 {
		dirs = []string{c.sc.wd}
	}
	overwrites := o.has("N", "timestamping", "c", "continue") && !noClobber
	for _, dir := range dirs {
		for _, u := range o.operands {
			wgetSave(st, c, filepath.Join(dir, wgetName(u)), noClobber, overwrites)
		}
	}
}

// wgetSave records what saving one download to target does.
func wgetSave(st *state, c *call, target string, noClobber, overwrites bool) {
	if !st.exists(target) {
		st.add(c, Effect{Kind: Create, Path: target})
		return
	}
	switch {
	case noClobber:
		st.askRemade(c, target)
	case overwrites:
		st.add(c, Effect{Kind: Write, Path: target}) // -N replaces a newer copy, -c appends to it
	default:
		// wget never replaces an existing file by default: it saves to NAME.1, NAME.2,
		// and so on. Recording a creation of NAME here would make undo delete the
		// file that was already there.
		for n := 1; ; n++ {
			if p := fmt.Sprintf("%s.%d", target, n); !st.exists(p) {
				st.add(c, Effect{Kind: Create, Path: p})
				break
			}
		}
	}
}

// wget's options that take the next word as their value, as wget 1.25.0 itself
// reports each ("requires an argument"). Leaving one out reads its value as an option:
// in --referer -O the -O is the referrer.
const wgetShortValued = "aeilnotwABDIOPQRTUXY"

var wgetLongValued = strings.Fields(`accept accept-regex append-output base bind-address body-data body-file
ca-certificate ca-directory certificate certificate-type ciphers compression config connect-timeout crl-file
cut-dirs default-page directory-prefix dns-timeout domains dot-style egd-file exclude-directories exclude-domains
execute follow-tags ftp-password ftp-user header hsts-file http-password http-user ignore-tags include-directories
input-file level limit-rate load-cookies local-encoding max-redirect method no output-document output-file password
pinnedpubkey post-data post-file prefer-family private-key private-key-type progress proxy-password proxy-user quota
random-file read-timeout referer regex-type reject reject-regex rejected-log remote-encoding retry-on-http-error
save-cookies secure-protocol start-pos timeout tries use-askpass user user-agent wait waitretry warc-dedup warc-file
warc-header warc-max-size warc-tempdir`)

// wgetOpts reads wget's options. -n takes the rest of its word, or the next one, as
// letters that are each an option: -ndp is -nd and -np, not -n -d -p.
func wgetOpts(args []string) optSet {
	o := parseOpts(args, wgetShortValued, wgetLongValued...)
	for _, letters := range o.values("n") {
		for _, l := range letters {
			o.flags["n"+string(l)] = ""
		}
	}
	return o
}

// wgetLongRead are the long options whose presence decides what the rule records.
var wgetLongRead = strings.Fields(`adjust-extension append-output backup-converted backups config
content-disposition continue convert-file-only convert-links default-page delete-after directory-prefix
execute force-directories hsts-file html-extension input-file mirror no-clobber no-no-clobber no-spider output-document
output-file page-requisites recursive restrict-file-names save-cookies timestamping trust-server-names
warc-file`)

// wgetShortened reports whether one of them may be given shortened, which wget reads
// and the rule does not (#552).
func wgetShortened(o optSet) bool {
	// --rejected-log is apart: --reject, another option, is a prefix of it.
	return o.has("rejected", "rejected-", "rejected-l", "rejected-lo") || slices.ContainsFunc(wgetLongRead, func(name string) bool {
		return longOptionAbbreviates(o, name) && !o.has(name)
	})
}

// wgetSpiders reports whether the line saves nothing because of --spider. --no-spider
// and a value such as =off take it back, and --delete-after with -nc still removes the
// file already there.
func wgetSpiders(o optSet) bool {
	return o.has("spider") && o.flags["spider"] == "" && !o.has("no-spider") &&
		!(o.has("nc", "no-clobber") && o.has("delete-after"))
}

// wgetHidesName reports whether the name saved to cannot be read from the URL: wget
// decodes %XX, may write a control byte as %XX (bytes 0-31 and 128-159, DEL too), and
// over FTP it expands patterns into the server's names and drops everything from a ;.
func wgetHidesName(u string) bool {
	for i := 0; i < len(u); i++ {
		if b := u[i]; b < ' ' || b >= 0x7f && b <= 0x9f {
			return true
		}
	}
	return strings.Contains(u, "%") ||
		strings.HasPrefix(strings.ToLower(u), "ftp") && strings.ContainsAny(u, "*?[;")
}

// wgetCutsName reports whether wget may shorten the name it saves to. wget 1.25.0
// cuts a name over 236 bytes; the bound is lower because a file system may allow
// less.
func wgetCutsName(u string) bool {
	return len(wgetName(u)) > 100
}

const wgetSendsWhy = "wget sends data to or changes state on a remote system"

// wgetBodyOptions are the long options that give wget a request body to send.
var wgetBodyOptions = strings.Fields(`post-data post-file body-data body-file`)

// wgetSends reports whether wget would send data or change state on the remote end:
// a request body, or a method other than GET or HEAD (#581). wget upper-cases the
// method it is given.
//
// wget takes a shortened option, so any prefix of those names counts. They are not in
// wgetLongRead: a send alone must not drop the plan for the line's file changes. An
// option not read in full asks anyway; this names the send in the warning. A
// shortened method whose value is a separate word, which is not read as its value
// here, counts as a send.
func wgetSends(o optSet) bool {
	reads := func(m string) bool { return strings.EqualFold(m, "GET") || strings.EqualFold(m, "HEAD") }
	for name, val := range o.flags { // the last value of a spelling, as wget obeys
		if len(name) < 2 { // a letter, not a long option
			continue
		}
		body := slices.ContainsFunc(wgetBodyOptions,
			func(long string) bool { return strings.HasPrefix(long, name) })
		if body || strings.HasPrefix("method", name) && !reads(val) {
			return true
		}
	}
	return false
}

// wgetReadOnly reports whether wget saves nothing it fetches and writes no file of
// its own either (#558). --spider does not stop -O: wget empties that file first.
// A send changes no file, so it is not asked about here: analyze.go does that (#581).
func wgetReadOnly(args []string) bool {
	o := wgetOpts(args)
	outputs := o.values("O", "output-document") // any of them may be the one wget obeys
	if wgetShortened(o) || slices.ContainsFunc(outputs, func(v string) bool { return v != "-" }) || len(outputs) == 0 && !wgetSpiders(o) {
		return false
	}
	files, unseen := wgetFiles(o)
	return unseen == "" && !slices.ContainsFunc(files, func(f string) bool { return !deviceOK(f) })
}

// wgetFiles lists the files wget writes besides what it downloads: the log, the
// cookie jar, the list of rejected URLs and the HSTS database. unseen says why when
// an option can name a file that cannot be read from the line.
func wgetFiles(o optSet) (files []string, unseen string) {
	for _, g := range o.given {
		switch g.name {
		case "o", "output-file", "a", "append-output":
			if g.val != "" && g.val != "-" { // - is standard output
				files = append(files, g.val)
			}
		case "save-cookies", "rejected-log", "hsts-file":
			if g.val != "" { // here - is a file of that name
				files = append(files, g.val)
			}
		case "warc-file":
			unseen = "wget --warc-file writes archives named from its value"
		case "config":
			unseen = "a wget config file can name a file to write"
		case "e", "execute":
			// wget ignores case, - and _ in the name of a .wgetrc command.
			name, _, _ := strings.Cut(g.val, "=")
			switch strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(name)) {
			case "robots", "useproxy", "httpproxy", "httpsproxy", "ftpproxy", "noproxy":
			default:
				unseen = "a wget -e command can name a file to write"
			}
		}
	}
	return files, unseen
}

// wgetSettingsVars choose a settings file wget reads before its command line:
// WGETRC, or .wgetrc under HOME, and the system one SYSTEM_WGETRC names.
var wgetSettingsVars = []string{"WGETRC", "SYSTEM_WGETRC", "HOME"}

// wgetSettingsChosen reports whether the line points wget at a settings file of its
// own choosing. A setting there can name a file wget writes, so what the line saves
// says nothing about what it overwrites (#580, checked against wget 1.25.0). The
// files the environment already names are the user's, and are not read here. env is
// that environment.
func wgetSettingsChosen(sc *scope, env []string) bool {
	return slices.ContainsFunc(wgetSettingsVars, func(k string) bool {
		if sc.envUnknown && !sc.touchesVar(k) {
			return false // env -i and sudo clear it, and wget reads its usual file
		}
		v, set, ok := sc.lookup(k, env)
		if !ok {
			return true
		}
		own, _, _ := newScope("").lookup(k, env)
		return set && v != "" && v != own && v != "/dev/null"
	})
}

// wgetName is the file name wget saves a URL to: the last path segment, or index.html
// when the path is empty or names a folder, with the query kept and its slashes written
// as %2F.
func wgetName(u string) string {
	u, _, _ = strings.Cut(u, "#")
	p, query, hasQuery := strings.Cut(u, "?")
	if _, rest, ok := strings.Cut(p, "://"); ok {
		p = rest
	}
	_, p, _ = strings.Cut(p, "/") // the host is never the name
	name := p[strings.LastIndexByte(p, '/')+1:]
	if name == "" || name == "." || name == ".." {
		name = "index.html"
	}
	if hasQuery {
		name += "?" + strings.ReplaceAll(query, "/", "%2F")
	}
	return name
}
