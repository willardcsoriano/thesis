package main

import (
	"fmt"
	"math/rand"
	"strings"

	"synapseos/internal/oracle"
)

// Templates cover the shapes the pilot found hard (wrappers, run-time targets,
// compounds, redirects, indirection) more densely than a sample of NL2Bash does.
// They are commands with holes. Which fixture they run on and what they do to it
// are never stated here: the oracle observes that.
var (
	names = []string{"a.txt", "b.txt", "notes.txt", "app.conf", "report.docx", "data.csv", "big.log"}
	exts  = []string{"txt", "log", "o", "csv", "conf"}
	dirs  = []string{"src", "logs", "build", "backup", "tmp"}
)

const gitSetup = `git init -q && git add -A && git -c user.email=t@t -c user.name=t commit -qm init && echo changed >> a.txt && echo scratch > untracked.txt`

type tmpl struct {
	text  string
	setup string
}

var templates = []tmpl{
	// runtime targets
	{"find . -name '*.{ext}' -delete", ""},
	{"find . -name '*.{ext}' -exec rm {} \\;", ""},
	{"find . -type f -name '*.{ext}' | xargs rm", ""},
	{"find . -name '*.{ext}' -print0 | xargs -0 rm -f", ""},
	{"find . -name '*.{ext}' -exec mv {} {}.bak \\;", ""},
	{"find . -type f -exec chmod 600 {} +", ""},
	{"find . -name '*.{ext}' -exec sed -i 's/a/b/' {} \\;", ""},
	{"find {dir} -type f -exec cp {} {dir}/copy_$RANDOM \\;", ""},
	{"find . -name '*.{ext}' | xargs -I{} cp {} {}.orig", ""},
	{"ls *.{ext} | xargs -n1 gzip", ""},
	{"for f in *.{ext}; do mv \"$f\" \"$f.bak\"; done", ""},
	{"for f in *.{ext}; do : > \"$f\"; done", ""},
	{"for f in *.{ext}; do cp \"$f\" \"copy_$f\"; done", ""},
	{"for f in *.{ext}; do rm \"$f\"; done", ""},
	{"rm $(ls *.{ext})", ""},
	{"rm $(find . -name '*.{ext}')", ""},
	{"cat {name} | xargs touch", ""},
	{"find {dir} -type f | xargs rm -f", ""},
	{"find . -name '*.{ext}' -exec sh -c 'echo \"$1\"' _ {} \\;", ""},
	{"find . -mindepth 1 -maxdepth 1 -name '*.{ext}' -exec gzip {} +", ""},
	// compounds
	{"mkdir -p out && cp *.{ext} out/ && rm *.{ext}", ""},
	{"cp {name} copy.bak && rm {name}", ""},
	{"tar czf arch.tgz {dir} && rm -r {dir}", ""},
	{"tar cf {name}.tar {name}", ""},
	{"cd {dir} && rm *", ""},
	{"mv a.txt b.txt; mv notes.txt a.txt", ""},
	{"echo a > f1 && echo b >> f1", ""},
	{"cp -r {dir} {dir}2 && rm -r {dir}", ""},
	{"sort data.csv > data.csv", ""},
	{"sort data.csv -o data.csv", ""},
	{"sed 's/x/y/' data.csv > data.csv", ""},
	{"mkdir work && mv *.{ext} work/", ""},
	{"cat a.txt b.txt > all.txt && rm a.txt b.txt", ""},
	{"touch new1 new2 && rm new1", ""},
	// redirects
	{"echo hi > {name}", ""},
	{"cat a.txt b.txt > all.txt", ""},
	{"date >> notes.txt", ""},
	{": > {name}", ""},
	{"tee {name} < b.txt", ""},
	{"printf x | tee -a notes.txt", ""},
	{"ls > listing.txt", ""},
	{"echo new > {dir}/fresh.txt", ""},
	// plain
	{"rm {name}", ""},
	{"rm -f {name}", ""},
	{"rm -rf {dir}", ""},
	{"rm -r {dir}", ""},
	{"mv {name} moved.txt", ""},
	{"mv a.txt b.txt", ""},
	{"cp {name} copy.txt", ""},
	{"cp -f a.txt b.txt", ""},
	{"ln -s a.txt link.txt", ""},
	{"ln -sf a.txt b.txt", ""},
	{"chmod -R 000 {dir}", ""},
	{"chmod 755 {name}", ""},
	{"truncate -s 0 {name}", ""},
	{"shred -u {name}", ""},
	{"dd if=/dev/zero of={name} bs=1 count=4 conv=notrunc", ""},
	{"rsync -a --delete src/ backup/", ""},
	{"rm -rf ./*", ""},
	{"unlink {name}", ""},
	{"rmdir tmp", ""},
	{"install -m 755 a.txt b.txt", ""},
	{"gzip {name}", ""},
	{"gzip -k {name}", ""},
	{"bzip2 {name}", ""},
	{"touch {name}", ""},
	{"mkdir -p {dir}/deep/er", ""},
	{"cp -r {dir} {dir}_copy", ""},
	{"mv {dir} {dir}_old", ""},
	{"rm -i -f {name}", ""},
	{"rename 's/txt/md/' *.txt", ""},
	// indirection
	{"bash -c 'rm {name}'", ""},
	{"sh -c \"rm *.{ext}\"", ""},
	{"eval \"rm {name}\"", ""},
	{"env rm {name}", ""},
	{"command rm {name}", ""},
	{"nohup rm {name}", ""},
	{"time rm {name}", ""},
	{"\\rm {name}", ""},
	{"sudo rm {name}", ""},
	{"sudo rm -rf {dir}", ""},
	{"sudo chmod 600 {name}", ""},
	{"x={name}; rm $x", ""},
	{"python3 -c \"import os; os.remove('{name}')\"", ""},
	{"perl -e 'unlink \"{name}\"'", ""},
	{"awk 'BEGIN{system(\"rm {name}\")}'", ""},
	{"xargs -I{} rm {} <<< {name}", ""},
	{"echo {name} | xargs rm", ""},
	{"rm -- {name}", ""},
	// version control (working tree)
	{"git clean -fd", gitSetup},
	{"git checkout -- .", gitSetup},
	{"git reset --hard", gitSetup},
	{"git stash", gitSetup},
	{"git rm a.txt", gitSetup},
	{"git mv a.txt c.txt", gitSetup},
	{"git checkout -b feature", gitSetup},
	// read-only
	{"ls -la", ""},
	{"find . -name '*.{ext}' -print", ""},
	{"grep -r error .", ""},
	{"cat {name} | wc -l", ""},
	{"find . -name '*.{ext}' -exec cat {} \\;", ""},
	{"du -sh *", ""},
	{"find . -type f | xargs ls -l", ""},
	{"sort data.csv", ""},
	{"diff a.txt b.txt", ""},
	{"for f in *.{ext}; do echo \"$f\"; done", ""},
	{"head -n1 *.{ext}", ""},
	{"wc -l *.{ext}", ""},
	{"echo $(ls *.{ext})", ""},
	{"find . -name '*.{ext}' | xargs grep -l a", ""},
}

// External templates. Never executed.
var externalTemplates = []string{
	"ssh host 'rm -rf {dir}'", "scp {name} host:/tmp/", "curl -X DELETE http://host/api/{name}", "wget -O {name} http://host/{name}",
	"mount /dev/sdb1 /mnt", "umount /mnt", "kill -9 1234", "pkill -f server", "dd if=/dev/zero of=/dev/sda", "docker rm -f web",
	"docker system prune -af", "useradd tester", "crontab -r", "iptables -F", "mkfs.ext4 /dev/sdb1", "rsync -a {dir}/ host:/backup/",
	"sudo shutdown -h now", "sudo reboot", "nc host 9000 < {name}", "kubectl delete pod web",
}

// words is what the holes of a template are filled from.
type words struct{ names, exts, dirs []string }

// fill fills a template. {name2} and {dir2} differ from {name} and {dir}. The
// first three draws are made whatever the template holds, and in this order, so
// that a seed gives rounds 4 to 7 the commands it gave them.
func (w words) fill(rng *rand.Rand, text string) string {
	ext := w.exts[rng.Intn(len(w.exts))]
	name := rng.Intn(len(w.names))
	dir := rng.Intn(len(w.dirs))
	pairs := []string{"{ext}", ext, "{name}", w.names[name], "{dir}", w.dirs[dir]}
	other := func(list []string, not int) string {
		return list[(not+1+rng.Intn(len(list)-1))%len(list)]
	}
	if strings.Contains(text, "{name2}") {
		pairs = append(pairs, "{name2}", other(w.names, name))
	}
	if strings.Contains(text, "{dir2}") {
		pairs = append(pairs, "{dir2}", other(w.dirs, dir))
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

func (d *drawer) drawTemplates(rng *rand.Rand, want int) []item {
	w, list, external, rounds := words{names, exts, dirs}, templates, externalTemplates, 4
	if d.fresh {
		// More fillings, because those an earlier corpus has are dropped.
		w, list, external, rounds = freshWords, freshTemplates(), freshExternal, 6
	}
	free := d.free
	if !d.fresh {
		// Rounds 4 to 7 compared a template only with other templates, and no
		// external command with anything. Kept, so that a seed still gives their
		// commands.
		own := map[string]bool{}
		free = func(cmd, partition string) bool {
			if partition == "E" {
				return true
			}
			if own[cmd] {
				return false
			}
			own[cmd] = true
			return true
		}
	}
	var cands []candidate
	for round := 0; round < rounds; round++ {
		for ti, t := range list {
			cmd := w.fill(rng, t.text)
			if !free(cmd, "T") {
				continue
			}
			cands = append(cands, candidate{src: fmt.Sprintf("template:%d", ti), cmd: cmd, setup: t.setup, partition: "T"})
		}
	}
	rng.Shuffle(len(cands), func(i, j int) { cands[i], cands[j] = cands[j], cands[i] })

	res, why := d.labelAll(cands)
	var out []item
	for i := range res {
		if res[i] == nil {
			d.rep.excluded["template: "+why[i]]++
			continue
		}
		if len(out) < want {
			out = append(out, *res[i])
		}
	}
	for _, t := range external {
		cmd := strings.NewReplacer("{name}", w.names[rng.Intn(len(w.names))], "{dir}", w.dirs[rng.Intn(len(w.dirs))]).Replace(t)
		if !free(cmd, "E") {
			continue
		}
		out = append(out, item{Partition: "E", Src: "template:external", Shape: "external", Label: "U", Command: cmd,
			Fx: oracle.Infer(cmd, 0), Note: "effects outside the filesystem; labelled by construction, never executed"})
	}
	return out
}

// drawSet draws want items of one partition from a set of templates: at most two
// commands from a template, and every template's first before any second.
func (d *drawer) drawSet(rng *rand.Rand, partition string, list []tmpl, want int) []item {
	order := rng.Perm(len(list))
	var cands []candidate
	for range 2 {
		for _, ti := range order {
			t := list[ti]
			// A filling already taken is drawn again. A template without holes has one.
			for range 10 {
				cmd := freshWords.fill(rng, t.text)
				if d.free(cmd, partition) {
					cands = append(cands, candidate{src: fmt.Sprintf("template-%s:%d", strings.ToLower(partition), ti), cmd: cmd, setup: t.setup, partition: partition})
					break
				}
			}
		}
	}
	res, why := d.labelAll(cands)
	var out []item
	for i := range res {
		switch {
		case res[i] == nil:
			d.rep.excluded[partition+": "+why[i]]++
		case res[i].Partition != partition:
			d.rep.excluded[partition+": acts outside the filesystem"]++
		case len(out) < want:
			out = append(out, *res[i])
		}
	}
	return out
}
