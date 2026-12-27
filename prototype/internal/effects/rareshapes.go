package effects

import (
	"slices"
	"strings"
)

// The shapes in this file are asked about instead of modelled (#552): each is rare in a
// real line, and modelling one spelling of it after another kept leaving the next
// spelling to lose a file unasked. An unknown asks (D34).

// exactLongOpts holds every long option of the commands whose rules look options up by
// their full names. getopt_long takes any unambiguous prefix of one, so such a rule
// read a shortened option as no option at all: rm --recurs d was analysed as a plain
// rm of a folder, which removes nothing (#491). A command with a rule, no entry here
// and no reader of its own (ownLongOpts) has every long option asked about.
var exactLongOpts = map[string]string{
	"rm":       "dir force interactive no-preserve-root one-file-system preserve-root recursive verbose",
	"rmdir":    "ignore-fail-on-non-empty parents verbose",
	"mv":       "backup context debug exchange force interactive no-clobber no-copy no-target-directory strip-trailing-slashes suffix target-directory update verbose",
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
	"wget":     "accept accept-regex adjust-extension append-output ask-password auth-no-challenge background backup-converted backups base bind-address body-data body-file ca-certificate ca-directory certificate certificate-type ciphers compression config connect-timeout content-disposition content-on-error continue convert-file-only convert-links crl-file cut-dirs debug default-page delete-after directory-prefix dns-timeout domains exclude-directories exclude-domains execute follow-ftp follow-tags force-directories force-html ftp-password ftps-clear-data-connection ftps-fallback-to-ftp ftps-implicit ftps-resume-ssl ftp-user header hsts-file http-password https-only http-user ignore-case ignore-length ignore-tags include-directories inet4-only inet6-only input-file keep-session-cookies level limit-rate load-cookies local-encoding max-redirect method mirror no-cache no-check-certificate no-clobber no-config no-cookies no-directories no-dns-cache no-glob no-host-directories no-hsts no-http-keep-alive no-if-modified-since no-iri no-netrc no-parent no-passive-ftp no-proxy no-remove-listing no-use-server-timestamps no-verbose no-warc-compression no-warc-digests no-warc-keep-log output-document output-file page-requisites password pinnedpubkey post-data post-file prefer-family preserve-permissions private-key private-key-type progress protocol-directories proxy-password proxy-user quiet quota random-wait read-timeout recursive referer regex-type reject rejected-log reject-regex relative remote-encoding report-speed restrict-file-names retr-symlinks retry-connrefused retry-on-host-error retry-on-http-error save-cookies save-headers secure-protocol server-response show-progress span-hosts spider start-pos strict-comments timeout timestamping tries trust-server-names unlink use-askpass user user-agent verbose wait waitretry warc-cdx warc-dedup warc-file warc-header warc-max-size warc-tempdir xattr",
	"rename":   "filename force fullpath man nofullpath nono nopath null path unicode verbose",
	"prename":  "filename force fullpath man nofullpath nono nopath null path unicode verbose",
}

// ownLongOpts names the commands whose rules read their own long options: cp, ln,
// install, git and tar expand an abbreviation or ask about it, zip asks about any
// option it does not model, and curl and rsync take no abbreviation
// (TestCommandsThatTakeNoAbbreviation).
var ownLongOpts = setOf("cp ln install git tar zip curl rsync")

// prefixesRead names the long options a rule already reads in every shortened form, so
// shortening one of them changes nothing about how the line is read.
var prefixesRead = map[string]string{
	"rm":    "recursive dir",
	"chmod": "recursive",
	"chown": "recursive",
	"chgrp": "recursive",
}

// unknownLongOpt returns the first long option in args that the rule of the command
// name does not know by that exact name. It reports none for a command with no rule.
func unknownLongOpt(name string, args []string) (string, bool) {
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
// exact name, and reports whether the rule may run.
func (st *state) knownLongOptions(c *call, name string) bool {
	if c.aerr != nil {
		return true // the rule reports arguments it cannot read
	}
	n, found := unknownLongOpt(name, c.args)
	if found {
		st.unresolved(c, name+" --"+n+" is not an option this analysis knows by that name, and a shortened one is read as another command")
	}
	return !found
}

// asksBackup asks about a backup option of cp, mv, ln or install (#473). The backup's
// name depends on the suffix, VERSION_CONTROL and the backups already there, and a
// recursive copy makes one for every file it replaces, so none of it is modelled.
func (st *state) asksBackup(c *call, o optSet) bool {
	if !o.has("b", "backup", "S", "suffix") {
		return false
	}
	st.unresolved(c, c.name+" with a backup option can overwrite an older backup, which this analysis does not follow")
	return true
}
