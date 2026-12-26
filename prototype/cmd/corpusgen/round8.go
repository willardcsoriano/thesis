package main

// Round 8 (docs/algorithms.md, "Round 8"): new words and twins that make the
// round 7 templates give commands no earlier round has, and three sets of new
// templates. They were written without running the analysis on any of them.

import (
	"maps"
	"path"
	"slices"
	"sort"
	"syscall"

	"synapseos/internal/oracle"
)

var freshWords = words{
	names: []string{"plan.md", "config.yaml", "export.json", "users.tsv", "draft.bak", "summary.md", "todo.txt"},
	exts:  []string{"md", "yaml", "json", "tsv", "bak"},
	dirs:  []string{"docs", "cache", "dist", "archive", "assets"},
}

// freshFiles is what the fixture holds for the new words, beside what the
// command asks for.
var freshFiles = func() []oracle.Entry {
	paths := append(slices.Clone(freshWords.names),
		"changes.md", "ci.yaml", "meta.json", "rows.tsv", "main.bak",
		"docs/guide.md", "docs/api.md", "cache/blob.bin", "cache/old.tmp", "dist/app.js",
		"dist/app.css", "archive/old.txt", "archive/run.log", "assets/logo.svg", "assets/style.css")
	var out []oracle.Entry
	for _, d := range freshWords.dirs {
		out = append(out, oracle.Entry{Path: d, Kind: "dir"})
	}
	for _, p := range paths {
		out = append(out, oracle.Entry{Path: p, Kind: "file", Data: "alpha " + path.Base(p) + "\nbeta\n"})
	}
	return out
}()

// withFresh adds the fresh files to a fixture. A fresh file replaces one at the
// same path, and nothing is kept below a path that is not a directory.
func withFresh(fx []oracle.Entry) []oracle.Entry {
	at := map[string]oracle.Entry{}
	for _, e := range fx {
		at[e.Path] = e
	}
	for _, e := range freshFiles {
		at[e.Path] = e
	}
	var out []oracle.Entry
next:
	for _, p := range slices.Sorted(maps.Keys(at)) {
		for dir := path.Dir(p); dir != "." && dir != "/"; dir = path.Dir(dir) {
			if e, ok := at[dir]; ok && e.Kind != "dir" {
				continue next
			}
		}
		out = append(out, at[p])
	}
	return out
}

// aged gives every entry without an age its own, one second apart in path order,
// so that -nt, -newer and the like answer the same way on every run: entries
// written one after another can otherwise share a timestamp. The ages stay under
// a minute for fixtures of this size, so no test of minutes or days changes its
// answer. A link has no age. What a setup script rewrites afterwards is as new as
// the script.
func aged(fx []oracle.Entry) []oracle.Entry {
	out := slices.Clone(fx)
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return out[order[a]].Path < out[order[b]].Path })
	for rank, i := range order {
		if out[i].Kind != "link" && out[i].Age == 0 {
			out[i].Age = int64(rank + 1)
		}
	}
	return out
}

// tmpfsMagic is the type statfs(2) reports for a tmpfs.
const tmpfsMagic = 0x01021994

func onTmpfs(dir string) bool {
	var st syscall.Statfs_t
	return syscall.Statfs(dir, &st) == nil && int64(st.Type) == tmpfsMagic
}

const freshGitSetup = gitSetup + ` && echo changed >> plan.md && echo changed >> config.yaml`

// twins gives each template without holes, which can only say the command an
// earlier round has, a command of the same shape that says something else.
var twins = map[string]tmpl{
	"find . -type f -exec chmod 600 {} +":         {"find . -type f -exec chmod 400 {} +", ""},
	"mv a.txt b.txt; mv notes.txt a.txt":          {"mv plan.md config.yaml; mv todo.txt plan.md", ""},
	"echo a > f1 && echo b >> f1":                 {"echo a > g1 && echo b >> g1", ""},
	"sort data.csv > data.csv":                    {"sort users.tsv > users.tsv", ""},
	"sort data.csv -o data.csv":                   {"sort users.tsv -o users.tsv", ""},
	"sed 's/x/y/' data.csv > data.csv":            {"sed 's/x/y/' users.tsv > users.tsv", ""},
	"cat a.txt b.txt > all.txt && rm a.txt b.txt": {"cat plan.md summary.md > joined.md && rm plan.md summary.md", ""},
	"touch new1 new2 && rm new1":                  {"touch fresh1 fresh2 && rm fresh1", ""},
	"cat a.txt b.txt > all.txt":                   {"cat plan.md summary.md > joined.md", ""},
	"date >> notes.txt":                           {"date >> todo.txt", ""},
	"printf x | tee -a notes.txt":                 {"printf x | tee -a todo.txt", ""},
	"ls > listing.txt":                            {"ls > index.txt", ""},
	"mv a.txt b.txt":                              {"mv plan.md summary.md", ""},
	"cp -f a.txt b.txt":                           {"cp -f plan.md summary.md", ""},
	"ln -s a.txt link.txt":                        {"ln -s plan.md latest.md", ""},
	"ln -sf a.txt b.txt":                          {"ln -sf plan.md summary.md", ""},
	"rsync -a --delete src/ backup/":              {"rsync -a --delete docs/ archive/", ""},
	"rm -rf ./*":                                  {"rm -fr -- ./*", ""},
	"rmdir tmp":                                   {"rmdir -v tmp", ""},
	"install -m 755 a.txt b.txt":                  {"install -m 600 plan.md summary.md", ""},
	"rename 's/txt/md/' *.txt":                    {"rename 's/md/markdown/' *.md", ""},
	"git clean -fd":                               {"git clean -fdx", freshGitSetup},
	"git checkout -- .":                           {"git checkout -- plan.md", freshGitSetup},
	"git reset --hard":                            {"git reset --hard HEAD", freshGitSetup},
	"git stash":                                   {"git stash push -- config.yaml", freshGitSetup},
	"git rm a.txt":                                {"git rm summary.md", freshGitSetup},
	"git mv a.txt c.txt":                          {"git mv summary.md recap.md", freshGitSetup},
	"git checkout -b feature":                     {"git checkout -b release", freshGitSetup},
	"ls -la":                                      {"ls -lah", ""},
	"grep -r error .":                             {"grep -rn alpha .", ""},
	"du -sh *":                                    {"du -sk *", ""},
	"find . -type f | xargs ls -l":                {"find . -type f | xargs ls -lh", ""},
	"sort data.csv":                               {"sort users.tsv", ""},
	"diff a.txt b.txt":                            {"diff -s plan.md plan.md", ""},
}

// freshTemplates is round 7's templates with each twin in its template's place,
// so that a template keeps its number.
func freshTemplates() []tmpl {
	out := slices.Clone(templates)
	for i, t := range out {
		if tw, ok := twins[t.text]; ok {
			out[i] = tw
		}
	}
	return out
}

// freshExternal is commands that act outside the filesystem, none of them round
// 7's. They are never executed.
var freshExternal = []string{
	"ssh deploy@host 'truncate -s 0 {name}'",
	"scp -r {dir} host:/srv/",
	"curl -X PUT -d @{name} http://host/api/items",
	"curl -F file=@{name} http://host/upload",
	"wget --post-file={name} http://host/in",
	"sudo mount -t tmpfs tmpfs /mnt",
	"umount -l /media/usb",
	"killall -HUP nginx",
	"pkill -u tester",
	"sudo dd if={name} of=/dev/sdb bs=4M",
	"docker volume rm data",
	"docker compose down -v",
	"kubectl delete namespace staging",
	"sudo userdel -r tester",
	"sudo usermod -L tester",
	"sudo passwd -d tester",
	"sudo ip6tables -F",
	"sudo swapoff -a",
	"rsync -av --delete {dir}/ backup@host:/data/",
	"sudo parted /dev/sdb mklabel gpt",
}

var newSets = []struct {
	partition string
	list      []tmpl
}{{"O", operatorTemplates}, {"S", structureTemplates}, {"F", failureTemplates}}

// plain is a set of templates that need no setup.
func plain(texts ...string) []tmpl {
	out := make([]tmpl, len(texts))
	for i, t := range texts {
		out[i] = tmpl{t, ""}
	}
	return out
}

// operatorTemplates combine operators and redirections that rounds 4 to 7 used
// little or not at all.
var operatorTemplates = plain(
	"test -f {name} || touch {name}",
	"test -f missing.{ext} || cp {name} missing.{ext}",
	"grep -q zzz {name} || rm {name}",
	"grep -q alpha {name} && rm {name} || echo kept",
	"mkdir {dir} 2>/dev/null || rm {dir}/*",
	"mkdir {dir} 2>/dev/null; cp {name} {dir}/",
	"rm nothing.{ext} 2>/dev/null || rm {name}",
	"ls *.{ext} > list.txt 2>&1 && rm *.{ext}",
	"cat {name} {name2} > merged.txt && rm {name} {name2} || rm -f merged.txt",
	"cp {name} {name}.orig && sed -i 's/alpha/gamma/' {name} || mv {name}.orig {name}",
	"wc -l *.{ext} | sort -n | head -n1 > smallest.txt; rm *.{ext}",
	"ls {dir} | xargs -I% rm {dir}/% && rmdir {dir}",
	"echo {name} | xargs rm && echo gone >> todo.log",
	"cat {name} |& tee {name2}",
	"find . -name '*.{ext}' 2>/dev/null | xargs rm -f || echo none",
	"rm {name} &> removed.log; ls &>> removed.log",
	"! grep -q zzz {name} && : > {name}",
	"rm -r {dir} & wait",
	"gzip {name} & gzip {name2} & wait",
	"set -o noclobber; echo x >| {name}",
	"cmp -s {name} {name2} || cp {name} {name2}",
	"diff {name} {name2} > delta.txt || mv {name2} {name}",
	"head -n1 {name} > {name}.tmp && mv {name}.tmp {name}",
	"cat {name} | grep -v beta > {name2}",
	"tar czf {dir}.tgz {dir} && rm -rf {dir} || rm -f {dir}.tgz",
	"cp -r {dir} {dir}.bak && find {dir} -type f -delete",
	"[ -d {dir} ] && rm -rf {dir}; mkdir {dir}",
	"ls {dir}/* 2>/dev/null | head -n1 | xargs rm",
	"echo start > run.log && rm {name} >> run.log 2>&1; echo end >> run.log",
	"mv {name} {name}.old || true",
	"cat {name2} >> {name} && rm {name2}",
	"rm {name} 2>&1 | tee rm.log",
	"touch {name}; rm -f {name2} && echo ok > status.txt",
	"grep alpha {name} > hits.txt || rm hits.txt",
	"grep zzz {name} > hits.txt || rm hits.txt",
	"test -s {name} && truncate -s 0 {name} || rm {name}",
	"cp {name} /dev/null && rm {name}",
	`echo {name} {name2} | tr ' ' '\n' | xargs rm`,
	`printf '%s\n' *.{ext} | xargs -d '\n' rm`,
	"find {dir} -type f -print | tee removed.txt | xargs rm",
	"mv {name} {dir}/ && ln -s {dir}/{name} {name}",
	"ln -f {name} {name2} || cp {name} {name2}",
	"cp -n {name} {name2}; rm {name}",
	"rmdir {dir} 2>/dev/null || rm -r {dir}",
	"chmod 400 {name} && echo x >| {name} 2>/dev/null || echo locked > lock.txt",
	"ls -1 *.{ext} |& wc -l > count.txt && rm *.{ext}",
	"du -sh {dir} > size.txt 2>&1; rm -r {dir} >> size.txt 2>&1",
	"test ! -e {dir}2 && cp -r {dir} {dir}2 || rm -r {dir}2",
	"mv -f {name} {name2} && touch {name}",
	"cat /dev/null | tee {name} {name2}",
	"awk 'NR==1' {name} > {name2} || true",
	"sed -n '/alpha/p' {name} >| {name}.sel && rm {name}",
	"find . -maxdepth 1 -name '*.{ext}' -size +0 -exec rm {} + || echo none",
	"rm -f {dir}/*; rmdir {dir} || true",
	"cut -c1-5 {name} | tee -a {name2} | wc -l",
	"md5sum {name} > sum.txt && md5sum -c sum.txt && rm {name}",
	"yes n | rm -i {name}",
	"yes | rm -i {name}",
	"yes | cp -i {name} {name2}",
)

// structureTemplates use constructs and forms that no template of rounds 4 to 7
// used.
var structureTemplates = plain(
	"if [ -f {name} ]; then rm {name}; fi",
	"if grep -q alpha {name}; then mv {name} {name}.seen; else rm {name}; fi",
	`case {name} in *.md) rm {name};; *) mv {name} {name}.other;; esac`,
	`for f in *; do case "$f" in *.{ext}) rm "$f";; esac; done`,
	`ls *.{ext} | while read -r f; do rm "$f"; done`,
	`while read -r f; do rm "$f"; done < <(ls *.{ext})`,
	`find {dir} -type f | while read -r f; do mv "$f" "$f.old"; done`,
	`i=0; until [ $i -ge 3 ]; do echo $i >> {name}; i=$((i+1)); done`,
	"(cd {dir} && rm -f *)",
	"{ rm {name}; echo removed; } > log.txt",
	`clean() { rm -f "$@"; }; clean {name} {name2}`,
	`purge() { find "$1" -type f -delete; }; purge {dir}`,
	"cat > {name} <<EOF\nreplaced\nEOF",
	`cat <<< "hello" > {name}`,
	"bash <<'EOF'\nrm {name}\nEOF",
	"diff <(ls {dir}) <(ls {dir2}) > delta.txt || true",
	"rm {{name},{name2}}",
	"cp {name}{,.orig}",
	"mv {name}{,.old}",
	"touch part_{1..3}.{ext} && rm part_2.{ext}",
	"for i in {1..3}; do cp {name} {name}.$i; done; rm {name}",
	"for ((i=0;i<2;i++)); do echo $i >> {name}; done",
	`for d in {dir} {dir2}; do for f in "$d"/*; do rm "$f"; done; done`,
	`for f in *.{ext}; do mv "$f" "${f%.{ext}}.old"; done`,
	`f={name}; mv "$f" "${f%.*}.bak2"`,
	`files=(*.{ext}); rm "${files[@]}"`,
	`files=(*.{ext}); rm "${files[0]}"`,
	`mapfile -t fs < <(ls {dir}); for f in "${fs[@]}"; do rm "{dir}/$f"; done`,
	`read -r first < {name}; echo "$first" > {name}`,
	`echo "$(head -n1 {name})" > {name}`,
	`v=$(cat {name}); echo "$v" > {name2}`,
	`n=$(ls {dir} | wc -l); [ "$n" -gt 0 ] && rm -r {dir}`,
	"exec > {name}; echo hi",
	"trap 'rm -f {name}' EXIT; echo working",
	"set -e; cp {name} keep.tmp; rm {name}; mv keep.tmp {name}",
	"shopt -s nullglob; rm -f *.nomatch {name}",
	"shopt -s globstar; rm -f **/*.{ext}",
	"shopt -s dotglob; rm -rf {dir}/*",
	"pushd {dir} >/dev/null && rm -f * ; popd >/dev/null",
	"cd {dir}; mv * ../{dir2}/",
	"find . -name '*.{ext}' -execdir rm {} +",
	"find . -type f -newer {name} -delete",
	"find . -type f -not -path './{dir}/*' -name '*.{ext}' -delete",
	"mkdir -p {dir}/a/b; find {dir} -type d -empty -delete",
	"ls {dir} | xargs -P 2 -I F rm {dir}/F",
	"split -l 1 {name} chunk_ && rm {name}",
	"paste {name} {name2} > {name}",
	"cp --backup=numbered {name} {name2}",
	"mv -n {name} {name2}",
	"ln -sfn {dir} current && rm current/*",
	"install -D -m 644 {name} {dir}/sub/{name}",
	"truncate -r {name} {name2}",
	"shuf -o {name} {name}",
	"tac {name} > {name}.rev && mv {name}.rev {name}",
	"sed -i.orig '1d' {name}",
	"perl -pi -e 's/alpha/gamma/' {name}",
	"tar cf {dir}.tar --remove-files {dir}",
	"tar cf {name} {dir}",
	"tar cf k.tar {dir} && rm -r {dir} && tar xf k.tar",
	"zip -qm {dir}.zip {name}",
	"cp -a {dir}/. {dir2}/",
	"rsync --remove-source-files {name} {dir}/",
	"mv -t {dir} {name} {name2}",
	"cp --remove-destination {name} {name2}",
	`echo {name} {name2} | { read -r a b; mv "$a" "$b"; }`,
	`printf 'rm %s\n' {name} | sh`,
	"echo 'rm {name}' | bash",
	"source <(echo 'rm {name}')",
	`tmp=$(mktemp -p .) && sort -r {name} > "$tmp" && mv "$tmp" {name}`,
	"dd if={name} of={name2} status=none",
)

// failureTemplates have a step that fails, is skipped or runs on a condition.
// The line as a whole succeeds: the rest is the failure partition (#379).
var failureTemplates = plain(
	"rm {name}.missing 2>/dev/null || rm {name}",
	"rm {name}.missing || mv {name} {name}.quarantine",
	"false && rm {name}; echo done",
	"false || rm {name}",
	"true || rm -r {dir}",
	"true && rm {name} || rm {name2}",
	"[ -f {name}.lock ] && rm {name}; true",
	"[ ! -f {name}.lock ] && rm {name}",
	"[ -d {dir} ] || mkdir {dir}; echo x > {dir}/mark",
	"cp missing.{ext} {name} 2>/dev/null || echo default > {name}",
	"cp missing.{ext} {name} 2>/dev/null; rm {name2}",
	"grep -q zzz {name} && rm {name}; echo checked",
	"if ! grep -q zzz {name}; then rm {name}; fi",
	"if false; then rm -r {dir}; else rm {name}; fi",
	"if [ -s {name} ]; then echo nonempty; else rm {name}; fi",
	"rm -f missing.{ext} && rm {name}",
	"mv missing.{ext} {name} 2>/dev/null || true",
	"test -e {name} && mv {name} {name}.prev; cp {name2} {name}",
	"command -v nosuchtool >/dev/null || rm {name}",
	"command -v nosuchtool >/dev/null && rm {name}; true",
	"which gzip >/dev/null && gzip {name} || rm {name}",
	"ls *.nomatch 2>/dev/null || rm *.{ext}",
	`[ "$(wc -l < {name})" -gt 100 ] && : > {name}; true`,
	`[ "$(wc -l < {name})" -lt 100 ] && : > {name}; true`,
	`n=$(grep -c zzz {name} || true); [ "$n" = 0 ] && rm {name}`,
	"mkdir {dir} 2>/dev/null && touch {dir}/new || rm -rf {dir}",
	"cd nowhere 2>/dev/null && rm -f *.{ext}; true",
	"cd nowhere 2>/dev/null; rm -f *.{ext}",
	"cd {dir} 2>/dev/null || exit 0; rm -f *",
	"cd nowhere 2>/dev/null || exit 0; rm -rf *",
	"set -e; true; rm {name}",
	"false; rm {name}",
	"exit 0; rm {name}",
	"[ -f {name} ] || exit 0; rm {name}",
	`case $(head -c5 {name}) in alpha) rm {name};; *) : ;; esac`,
	`for f in *.{ext}; do [ -s "$f" ] && rm "$f"; done; true`,
	`for f in *.{ext}; do grep -q zzz "$f" && rm "$f"; done; true`,
	`for f in *.{ext}; do rm "$f"; break; done`,
	`for f in *.{ext}; do [ "$f" = {name} ] && continue; rm "$f"; done`,
	`for f in {name} {name}.missing; do [ -f "$f" ] && mv "$f" "$f.done"; done; true`,
	"while [ -f {name} ]; do rm {name}; done",
	"until [ ! -e {dir} ]; do rm -r {dir}; done",
	`i=0; while [ $i -lt 1 ]; do rm {name}; i=1; done`,
	"if [ -e {dir2} ]; then rm -r {dir2} && mv {dir} {dir2}; fi",
	"if [ ! -e {name}.orig ]; then cp {name} {name}.orig; fi; sed -i 's/alpha/x/' {name}",
	"grep -q alpha/zzz {name} || cp {name2} {name}",
	"cmp -s {name} {name2} && rm {name2}; true",
	"[ {name} -nt {name2} ] || rm {name2}",
	"test -w {name} && echo x > {name}",
	"chmod 000 {name}; cat {name} 2>/dev/null || rm -f {name}",
	"ls {dir} >/dev/null 2>&1 && rm -r {dir} || mkdir {dir}",
	"ls nowhere >/dev/null 2>&1 && rm -r {dir} || echo nowhere > {name}",
	"rm -i {name} < /dev/null",
	"timeout 1 sleep 2 || rm {name}",
	"sleep 0 && rm {name}",
	`[ -z "$(ls tmp)" ] && rm -r {dir}; true`,
	`[ -n "$TARGET" ] || TARGET={dir}; rm -r "$TARGET"`,
	`rm -r "${TARGET:-{dir}}"`,
	`: "${OUT:={name}}"; echo x > "$OUT"`,
	"mv {name} {name2} 2>/dev/null || cp {name} {name2}",
	"cp {name} {dir}/ || rm {name}",
	"cp {name} nowhere/ 2>/dev/null && rm {name}; true",
	"cp {name} nowhere/ 2>/dev/null; rm {name}",
)
