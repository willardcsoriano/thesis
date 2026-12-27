package effects

import "strings"

// GNU tar accepts any unique prefix of a long option (--one-top for --one-top-level,
// --strip for --strip-components), so the rule has to read the full name or it misses
// the option. tarLongNames is every long option of GNU tar 1.35, from `tar --usage`;
// tarLongName resolves a name as typed to the full name. A prefix that matches several
// options is an error in tar and runs nothing, but the rule asks about it rather than
// trust a table that may be older than the tar installed.
var tarLongNames = strings.Fields(`absolute-names acls add-file after-date anchored append atime-preserve
auto-compress backup blocking-factor block-number bzip2 catenate check-device check-links checkpoint
checkpoint-action clamp-mtime compare compress concatenate confirmation create delay-directory-restore delete
dereference diff directory exclude exclude-backups exclude-caches exclude-caches-all exclude-caches-under
exclude-from exclude-ignore exclude-ignore-recursive exclude-tag exclude-tag-all exclude-tag-under exclude-vcs
exclude-vcs-ignores extract file files-from force-local format full-time get gnu group group-map gunzip gzip
hard-dereference help hole-detection ignore-case ignore-command-error ignore-failed-read ignore-zeros
incremental index-file info-script interactive keep-directory-symlink keep-newer-files keep-old-files label
level list listed-incremental lzip lzma lzop mode mtime multi-volume newer newer-mtime new-volume-script no-acls
no-anchored no-auto-compress no-check-device no-delay-directory-restore no-ignore-case no-ignore-command-error
no-null no-overwrite-dir no-quote-chars no-recursion no-same-owner no-same-permissions no-seek no-selinux
no-unquote no-verbatim-files-from no-wildcards no-wildcards-match-slash no-xattrs null numeric-owner occurrence
old-archive oldgnu one-file-system one-top-level overwrite overwrite-dir owner owner-map pax pax-option
portability posix preserve-order preserve-permissions quote-chars quoting-style read-full-records record-size
recursion recursive-unlink remove-files restrict rmt-command rsh-command same-order same-owner same-permissions
seek selinux show-defaults show-omitted-dirs show-snapshot-field-ranges show-stored-names
show-transformed-names skip-old-files sort sparse sparse-version starting-file strip-components suffix
tape-length test-label to-command to-stdout totals touch transform uncompress ungzip unlink-first unquote update
usage use-compress-program ustar utc v7 verbatim-files-from verbose verify version volno-file warning wildcards
wildcards-match-slash xattrs xattrs-exclude xattrs-include xform xz zstd`)

// tarLongName returns the full name of the long option typed as name (without the
// dashes). An exact name wins over a longer one it prefixes (--posix). A name that
// matches no option is returned as typed: tar rejects it. ambiguous is set when
// several options start with name, in which case the name is returned as typed.
func tarLongName(name string) (full string, ambiguous bool) {
	if name == "" {
		return name, false
	}
	found := ""
	n := 0
	for _, l := range tarLongNames {
		if l == name {
			return l, false
		}
		if strings.HasPrefix(l, name) {
			found = l
			n++
		}
	}
	switch n {
	case 0:
		return name, false
	case 1:
		return found, false
	}
	return name, true
}

// tarArchiveDir is the folder --one-top-level uses when it is given no name: the
// archive's file name without its .tar suffix. GNU tar derives it from other suffixes
// too (.tgz, .tar.gz) and refuses some (.tar.xz, .tar.zst), by rules not read here, so
// those names, and one with nothing before the suffix, give ok false.
func tarArchiveDir(archive string) (dir string, ok bool) {
	base := archive
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	dir, found := strings.CutSuffix(base, ".tar")
	return dir, found && dir != ""
}
