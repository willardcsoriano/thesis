package effects

import (
	"path/filepath"
	"slices"
	"strings"
)

// The shapes in this file are asked about (#552): each is rare in a real line, and
// modelling one spelling of it after another kept leaving the next spelling to lose a
// file unasked. An unknown asks (D34). The ask is IssueUnfollowed: what the rules still
// read is listed and captured before the approved line runs, so an asked line keeps the
// copies it would have had.

// exactLongOpts lists, for the commands whose rules look options up by their full
// names, the long options a line may spell out without being asked about. getopt_long
// takes any unambiguous prefix of one, so such a rule read a shortened option as no
// option at all: rm --recurs d was analysed as a plain rm of a folder, which removes
// nothing (#491). A command with a rule, no entry here and no reader of its own
// (ownLongOpts) has every long option asked about.
var exactLongOpts = map[string]string{
	"rm":       "dir force interactive no-preserve-root one-file-system preserve-root recursive verbose",
	"rmdir":    "ignore-fail-on-non-empty parents verbose",
	"mkdir":    "context mode parents verbose",
	"touch":    "date no-create no-dereference reference time",
	"chmod":    "changes dereference no-dereference no-preserve-root preserve-root quiet recursive reference silent verbose",
	"chown":    "changes dereference from no-dereference no-preserve-root preserve-root quiet recursive reference silent verbose",
	"chgrp":    "changes dereference from no-dereference no-preserve-root preserve-root quiet recursive reference silent verbose",
	"sed":      "debug expression file follow-symlinks in-place line-length null-data posix quiet regexp-extended sandbox separate silent unbuffered",
	"truncate": "io-blocks no-create reference size",
	"tee":      "append ignore-interrupts output-error",
	"shred":    "exact force iterations random-source remove size verbose zero",
	"sort":     "batch-size buffer-size check compress-program debug dictionary-order field-separator files0-from general-numeric-sort human-numeric-sort ignore-case ignore-leading-blanks ignore-nonprinting key merge month-sort numeric-sort output parallel random-sort random-source reverse sort stable temporary-directory unique version-sort zero-terminated",
	"uniq":     "all-repeated check-chars count group ignore-case repeated skip-chars skip-fields unique zero-terminated",
	"gzip":     "best decompress fast force keep license list name no-name quiet recursive rsyncable stdout suffix synchronous test verbose",
	"gunzip":   "force keep list name no-name quiet recursive stdout suffix synchronous test verbose",
	"bzip2":    "best compress decompress fast force keep license quiet small stdout test verbose",
	"bunzip2":  "best compress decompress fast force keep license quiet small stdout test verbose",
	"xz":       "compress decompress extreme force keep list long-help quiet stdout test threads verbose",
	"unxz":     "compress decompress extreme force keep list long-help quiet stdout test threads verbose",
	"zstd":     "adapt auto-threads compress decompress exclude-compressed fast filelist force format keep long maxdict no-dictID output-dir-flat output-dir-mirror patch-from priority quiet rm rsyncable single-thread size-hint stdout stream-size target-compressed-block-size test trace train ultra verbose",
	"unzstd":   "force keep quiet rm stdout test verbose",
	"wget":     "accept accept-regex adjust-extension append-output ask-password auth-no-challenge background backup-converted backups base bind-address body-data body-file ca-certificate ca-directory certificate certificate-type ciphers compression config connect-timeout content-disposition content-on-error continue convert-file-only convert-links crl-file cut-dirs debug default-page delete-after directory-prefix dns-timeout domains exclude-directories exclude-domains execute follow-ftp follow-tags force-directories force-html ftp-password ftps-clear-data-connection ftps-fallback-to-ftp ftps-implicit ftps-resume-ssl ftp-user header hsts-file html-extension http-password https-only http-user ignore-case ignore-length ignore-tags include-directories inet4-only inet6-only input-file keep-session-cookies level limit-rate load-cookies local-encoding max-redirect method mirror no-cache no-check-certificate no-clobber no-config no-cookies no-directories no-dns-cache no-glob no-host-directories no-hsts no-http-keep-alive no-if-modified-since no-iri no-netrc no-no-clobber no-parent no-passive-ftp no-proxy no-remove-listing no-spider no-use-server-timestamps no-verbose no-warc-compression no-warc-digests no-warc-keep-log output-document output-file page-requisites password pinnedpubkey post-data post-file prefer-family preserve-permissions private-key private-key-type progress protocol-directories proxy-password proxy-user quiet quota random-wait read-timeout recursive referer regex-type reject rejected-log reject-regex relative remote-encoding report-speed restrict-file-names retr-symlinks retry-connrefused retry-on-host-error retry-on-http-error save-cookies save-headers secure-protocol server-response show-progress span-hosts spider start-pos strict-comments timeout timestamping tries trust-server-names unlink use-askpass user user-agent verbose wait waitretry warc-cdx warc-dedup warc-file warc-header warc-max-size warc-tempdir xattr",
	"rename":   "filename force fullpath man nofullpath nono nopath null path unicode verbose",
	"prename":  "filename force fullpath man nofullpath nono nopath null path unicode verbose",
}

// ownLongOpts names the commands whose rules read their own long options: cp, mv, ln,
// install, git and tar expand an abbreviation or ask about it, zip asks about any
// option it does not model, curl is checked by shortenedCurlOpt, and rsync takes
// no abbreviation (TestRsyncTakesNoAbbreviation).
var ownLongOpts = setOf("cp mv ln install git tar zip rsync")

// prefixesRead names the long options a rule already reads in every shortened form, so
// shortening one of them changes nothing about how the line is read.
var prefixesRead = map[string]string{
	"rm":    "recursive dir",
	"chmod": "recursive",
	"chown": "recursive",
	"chgrp": "recursive",
}

// curlRead are the long options ruleCurl and curlSends read, and cookie, a whole
// option that starts like one of them.
var curlRead = strings.Fields("config cookie cookie-jar data data-ascii data-binary data-raw data-urlencode dump-header " +
	"form form-string get json output output-dir remote-name request stderr trace trace-ascii upload-file " +
	"alt-svc etag-save globoff hsts libcurl next remote-header-name remote-name-all ssl ssl-sessions write-out")

// shortenedCurlOpt returns the first long option in args that is the start of one
// curl's rule reads. Some curl builds take such a start as the whole option and
// others refuse it, so --outpu may write a file. Every other option of curl is
// left alone: the rule names too few of them to ask about the rest.
func shortenedCurlOpt(args []string) (string, bool) {
	for _, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "--") {
			continue
		}
		n, _, _ := strings.Cut(a[2:], "=")
		if n != "" && !slices.Contains(curlRead, n) && slices.ContainsFunc(curlRead, func(o string) bool { return strings.HasPrefix(o, n) }) {
			return n, true
		}
	}
	return "", false
}

// unknownLongOpt returns the first long option in args that the rule of the command
// name does not know by that exact name. It reports none for a command with no rule.
func unknownLongOpt(name string, args []string) (string, bool) {
	if name == "curl" {
		return shortenedCurlOpt(args)
	}
	if _, ok := rules[name]; !ok || ownLongOpts[name] {
		return "", false
	}
	known := setOf(exactLongOpts[name] + " help version")
	for _, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "--") {
			continue
		}
		n, _, _ := strings.Cut(a[2:], "=")
		if !known[n] && (n == "" || !slices.ContainsFunc(strings.Fields(prefixesRead[name]), func(o string) bool { return strings.HasPrefix(o, n) })) {
			return n, true
		}
	}
	return "", false
}

// knownLongOptions asks about a long option the command's rule does not know by that
// exact name. The rule still runs, so that what it does read is captured.
func (st *state) knownLongOptions(c *call, name string) {
	if c.aerr != nil {
		return // the rule reports arguments it cannot read
	}
	if n, found := unknownLongOpt(name, c.args); found {
		st.issue(IssueUnfollowed, c.src, name+" --"+n+" is not an option this analysis knows by that name, and a shortened one is read as another command")
	}
}

// asksBackup asks about a backup option of cp, mv, ln or install (#473). The backup's
// name depends on the suffix, VERSION_CONTROL and the backups already there, and a
// recursive copy makes one for every file it replaces, so the name predicted for a
// file named on the line is saved, and the line asks all the same.
func (st *state) asksBackup(c *call, o optSet) {
	if o.has("b", "backup", "S", "suffix") {
		st.issue(IssueUnfollowed, c.src, c.name+" with a backup option can overwrite an older backup, which this analysis may not follow")
	}
}

// gitDirThroughLine asks where -C walks a name that an earlier part of the line
// removed, moved or made into a link: git then works in another folder than the one
// on disk now, which everything here is read from.
func (st *state) gitDirThroughLine(c *call, dir string) {
	cur := c.sc.wd
	if filepath.IsAbs(dir) {
		cur = "/"
	}
	for _, part := range strings.Split(dir, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		cur = filepath.Join(cur, part)
		if st.isLink(cur) || st.virt.wasRemoved(cur) {
			st.issue(IssueUnfollowed, c.src, "runs git in a folder that an earlier part of the line removes, moves or links, so what it reaches is not known beforehand")
			return
		}
	}
}

// gitOddNames asks where the commit checkout, switch or restore takes by a name may
// not be the one read here: a name that is both a branch and a tag, where git takes
// the branch and rev-parse the tag, and "-" or @{-N} where no earlier branch can be
// told, so that git may read "-" as the name of a file.
func (st *state) gitOddNames(c *call, wd, root, sub string, rest []string) {
	po, names, _, _ := gitCheckoutOperands(sub, rest)
	if sub == "restore" {
		names = nil
		for _, k := range []string{"s", "source"} {
			if v, ok := po.flags[k]; ok {
				names = append(names, v)
			}
		}
	}
	for _, name := range names {
		if name == "-" {
			name = "@{-1}"
		}
		if strings.HasPrefix(name, "@{-") {
			// rev-parse finds a branch's name ambiguous where a tag shares it, so the
			// name is asked for in the one form that does not look it up.
			sc := c.sc.clone()
			sc.wd = root
			cc := *c
			cc.sc = sc
			out, ok := st.dryChecked(&cc, append(append([]string{}, gitSafe...), "check-ref-format", "--branch", name), false, "128")
			if !ok {
				return
			}
			if branch := strings.TrimSpace(string(out)); branch != "" {
				name = branch
			} else if id, answered := st.gitResolve(c, wd, name, "tree"); answered && id == "" {
				st.issue(IssueUnfollowed, c.src, "the earlier branch that "+name+" stands for cannot be told")
				continue
			}
		}
		if st.gitBranchAndTag(c, root, name) {
			st.issue(IssueUnfollowed, c.src, "the name "+name+" is both a branch and a tag")
		}
	}
}

// gitRemoteBranches lists the remote branches git may make the branch name from: those
// under refs/remotes/<remote>/, and wherever else a remote's fetch refspec files it,
// which a remote with a "/" in its name or a refspec of its own does. c is the call
// in the repository's root.
func (st *state) gitRemoteBranches(c, cc *call, name string) []string {
	listed, ok := st.dry(cc, append(append([]string{}, gitSafe...), "for-each-ref", "--format=%(refname)", "refs/remotes/*/"+name))
	if !ok {
		return nil
	}
	refs := strings.Fields(string(listed))
	specs, ok := st.dryChecked(cc, append(append([]string{}, gitSafe...), "config", "-z", "--get-regexp", `^remote\..*\.fetch$`), false, "1")
	if !ok {
		return refs
	}
	for _, rec := range strings.Split(string(specs), "\x00") {
		_, spec, ok := strings.Cut(rec, "\n")
		if !ok {
			continue
		}
		src, dst, ok := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		if !ok || dst == "" {
			continue
		}
		branch := "refs/heads/" + name
		if pre, post, glob := strings.Cut(src, "*"); glob {
			if len(branch) < len(pre)+len(post) || !strings.HasPrefix(branch, pre) || !strings.HasSuffix(branch, post) {
				continue
			}
			dst = strings.Replace(dst, "*", branch[len(pre):len(branch)-len(post)], 1)
		} else if src != branch {
			continue
		}
		if slices.Contains(refs, dst) {
			continue
		}
		// Only a ref that is there is read on: a name that is none would be looked
		// for again as a branch of a remote.
		if id, answered := st.gitResolve(c, cc.sc.wd, dst, "tree"); answered && id != "" {
			refs = append(refs, dst)
		}
	}
	return refs
}
