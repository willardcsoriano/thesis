package planopt

import (
	"fmt"
	"math/rand"
	"strings"
)

// Families are the six kinds of instance the design names, in order.
var Families = []string{
	"dir-removal",      // removals under a directory captured whole
	"git-reset",        // tracked, modified and committed files under a git reset
	"overwrite-remove", // an overwrite and a removal of the same path
	"mode-change",      // chmod, alone and beside a removal or a write
	"move",             // mv, onto a free name and onto an existing one
	"created-on-line",  // paths the line itself made before it changed them
}

// sizes are file sizes in bytes, from a few bytes to a few hundred KB.
var sizes = []int{3, 40, 700, 5000, 60000, 300000}

// fileNames are drawn for the fixture's files.
var fileNames = []string{"a.txt", "b.txt", "c.log", "notes.md", "data.csv", "x.cfg", "main.go", "r.txt"}

type builder struct{ lines []string }

func (b *builder) add(format string, args ...any) {
	b.lines = append(b.lines, fmt.Sprintf(format, args...))
}

// file makes path with n bytes of content that differ from file to file.
func (b *builder) file(path string, n int) {
	if i := strings.LastIndex(path, "/"); i > 0 {
		b.add("mkdir -p %s", path[:i])
	}
	b.add("yes %s | head -c %d > %s", path[strings.LastIndex(path, "/")+1:], n, path)
}

func (b *builder) script() string { return strings.Join(b.lines, "\n") + "\n" }

const gitInit = "git init -q\ngit config user.email t@t\ngit config user.name t"

type pick struct{ r *rand.Rand }

func (p pick) size() int { return sizes[p.r.Intn(len(sizes))] }

// names returns n distinct file names.
func (p pick) names(n int) []string {
	perm := p.r.Perm(len(fileNames))
	out := make([]string, n)
	for i := range out {
		out[i] = fileNames[perm[i]]
	}
	return out
}

// Generate draws per instances of each family from seed. A family's instances
// are distinct; the draw is deterministic in (seed, per).
func Generate(seed int64, per int) []Instance {
	var out []Instance
	for fi, fam := range Families {
		r := rand.New(rand.NewSource(seed + int64(fi)*7919))
		p := pick{r}
		seen := map[string]bool{}
		for attempts := 0; len(seen) < per && attempts < per*50; attempts++ {
			in := draw(fam, p)
			in.Family = fam
			if k := in.Setup + "\x00" + in.Cmd; !seen[k] {
				seen[k] = true
				out = append(out, in)
			}
		}
	}
	return out
}

func draw(fam string, p pick) Instance {
	switch fam {
	case "dir-removal":
		return drawDir(p)
	case "git-reset":
		return drawGit(p)
	case "overwrite-remove":
		return drawOverwrite(p)
	case "mode-change":
		return drawMode(p)
	case "move":
		return drawMove(p)
	default:
		return drawCreated(p)
	}
}

func choose(p pick, cmds []string) string { return cmds[p.r.Intn(len(cmds))] }

func drawDir(p pick) Instance {
	var b builder
	k := 1 + p.r.Intn(3)
	fs := p.names(k + 1)
	for _, f := range fs[:k] {
		b.file("d/"+f, p.size())
	}
	sub := p.r.Intn(2) == 0
	if sub {
		b.file("d/sub/"+fs[k], p.size())
		if p.r.Intn(2) == 0 {
			b.file("d/sub/z.txt", p.size())
		}
	}
	b.file("other.txt", p.size())
	cmds := []string{
		"rm -r d", "rm -rf d",
		fmt.Sprintf("rm d/%s && rm -r d", fs[0]),
		"rm -r d && echo z > other.txt",
		"rm d/" + fs[0],
		"rm -r d other.txt",
	}
	if k > 1 {
		cmds = append(cmds, fmt.Sprintf("rm d/%s d/%s", fs[0], fs[1]), "rm d/*.txt")
	}
	if sub {
		cmds = append(cmds, "rm -r d/sub", "rm -r d/sub && rm d/"+fs[0])
	}
	return Instance{Setup: b.script(), Cmd: choose(p, cmds)}
}

func drawGit(p pick) Instance {
	var b builder
	b.add(gitInit)
	fs := p.names(3)
	b.file(fs[0], p.size())
	b.file(fs[1], p.size())
	b.add("git add -A\ngit commit -qm one")
	b.add("echo more >> %s", fs[0])
	b.file(fs[2], p.size())
	b.add("git add -A\ngit commit -qm two")
	if p.r.Intn(2) == 0 {
		b.add("echo dirty >> %s", fs[1]) // modified, uncommitted
	}
	if p.r.Intn(2) == 0 {
		b.file("u.txt", p.size()) // untracked
	}
	cmds := []string{
		"git reset --hard HEAD~1", "git reset --hard", "git reset --hard HEAD",
		"git checkout -- " + fs[1], "git restore " + fs[1],
		"git checkout HEAD~1 -- " + fs[0],
		"git reset --hard HEAD~1 && rm " + fs[1],
		"git reset --soft HEAD~1",
		"git reset HEAD~1",
		"git checkout .",
	}
	return Instance{Setup: b.script(), Cmd: choose(p, cmds), Repo: "."}
}

func drawOverwrite(p pick) Instance {
	var b builder
	fs := p.names(2)
	f, g := fs[0], fs[1]
	b.file(f, p.size())
	b.file(g, p.size())
	cmds := []string{
		fmt.Sprintf("echo x > %s && rm %s", f, f),
		fmt.Sprintf("rm %s && echo x > %s", f, f),
		fmt.Sprintf("cat %s > %s", g, f),
		fmt.Sprintf("echo x >> %s", f),
		fmt.Sprintf("sed -i 's/%s/Z/' %s", f[:1], f),
		fmt.Sprintf(": > %s", f),
		fmt.Sprintf("echo x > %s; rm %s", f, g),
		fmt.Sprintf("cp %s %s && rm %s", g, f, g),
		fmt.Sprintf("truncate -s 0 %s", f),
		fmt.Sprintf("echo x > %s && echo y > %s", f, f),
		fmt.Sprintf("cp %s %s", g, f),
	}
	return Instance{Setup: b.script(), Cmd: choose(p, cmds)}
}

func drawMode(p pick) Instance {
	var b builder
	fs := p.names(3)
	b.file(fs[0], p.size())
	b.file(fs[1], p.size())
	b.file("d/"+fs[2], p.size())
	cmds := []string{
		"chmod 600 " + fs[0],
		"chmod -R go-rwx d",
		fmt.Sprintf("chmod +x %s && rm %s", fs[0], fs[1]),
		fmt.Sprintf("chmod 600 d/%s && rm -r d", fs[2]),
		"chmod u-w " + fs[0],
		fmt.Sprintf("chmod 600 %s && echo x > %s", fs[0], fs[0]),
		"chmod 755 d",
		fmt.Sprintf("chmod 600 %s %s", fs[0], fs[1]),
		fmt.Sprintf("chmod 600 d/%s && echo x > d/%s", fs[2], fs[2]),
		"chmod -R 700 d && rm -r d",
	}
	return Instance{Setup: b.script(), Cmd: choose(p, cmds)}
}

func drawMove(p pick) Instance {
	var b builder
	fs := p.names(3)
	a, c := fs[0], fs[1]
	b.file(a, p.size())
	if p.r.Intn(2) == 0 {
		b.file(c, p.size()) // an existing destination
	}
	b.file("d/"+fs[2], p.size())
	cmds := []string{
		fmt.Sprintf("mv %s %s", a, c),
		fmt.Sprintf("mv %s d/", a),
		"mv d d2",
		fmt.Sprintf("mv %s %s && mv %s n.txt", a, c, c),
		fmt.Sprintf("mv %s %s && echo x > %s", a, c, a),
		fmt.Sprintf("mv d/%s .", fs[2]),
		fmt.Sprintf("mv %s %s && rm d/%s", a, c, fs[2]),
		fmt.Sprintf("mv %s %s && echo x > %s", a, c, c),
	}
	return Instance{Setup: b.script(), Cmd: choose(p, cmds)}
}

func drawCreated(p pick) Instance {
	var b builder
	fs := p.names(2)
	b.file(fs[0], p.size())
	b.file(fs[1], p.size())
	cmds := []string{
		"touch n && rm n",
		"mkdir n && echo x > n/f && rm -r n",
		"echo x > n && echo y > n",
		fmt.Sprintf("cp %s n && chmod 600 n && rm n", fs[0]),
		"echo x > n && mv n m",
		fmt.Sprintf("echo x > n && echo y >> n && rm %s", fs[0]),
		fmt.Sprintf("cp %s n && rm %s && mv n %s", fs[0], fs[0], fs[0]),
		fmt.Sprintf("mkdir n && cp %s n/ && rm n/%s && rmdir n", fs[0], fs[0]),
		fmt.Sprintf("echo x > n && cat n > %s", fs[1]),
	}
	return Instance{Setup: b.script(), Cmd: choose(p, cmds)}
}
