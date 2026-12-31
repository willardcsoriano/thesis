package claudecode

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*$`)

// AskVersion runs argv, a CLI's --version, with no network, no environment of
// the operator's and every hidden directory empty, so that it can find no
// sign-in, and returns what it printed. ro are the only host paths mounted
// into those empty directories; path is its PATH.
func AskVersion(ctx context.Context, bwrap string, ro []Mount, path string, argv []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
	for _, d := range hidden {
		if fi, err := os.Lstat(d); err == nil && fi.IsDir() {
			args = append(args, "--tmpfs", d)
		}
	}
	for _, m := range ro {
		args = append(args, "--ro-bind", m.Host, m.At)
	}
	args = append(args, "--setenv", "HOME", "/tmp", "--setenv", "PATH", path, "--chdir", "/tmp", "--")
	args = append(args, argv...)
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bwrap, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	name := filepath.Base(argv[0])
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s --version in the sandbox: %w (%s)", name, err, OneLine(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// ParseVersion says whether s is a version number and nothing else.
func ParseVersion(s string) (string, bool) { return s, versionRE.MatchString(s) }

// InstalledVersion is what the installed Claude Code says it is: 2.1.358
// prints "2.1.358 (Claude Code)". Its stream names its version too, but only
// once a turn has been made.
func InstalledVersion(ctx context.Context, bwrap string, in Install) (string, error) {
	sb := Sandbox{Install: in}
	ro := []Mount{{in.PackageDir, toolPkg}}
	path := "/usr/bin:/bin"
	if in.NodePrefix != "" {
		ro = append(ro, Mount{in.NodePrefix, toolNode})
		path = toolNode + "/bin:" + path
	}
	out, err := AskVersion(ctx, bwrap, ro, path, []string{sb.Exe(), "--version"})
	if err != nil {
		return "", err
	}
	v, _, _ := strings.Cut(out, " ")
	if v, ok := ParseVersion(v); ok {
		return v, nil
	}
	return "", fmt.Errorf("claude --version printed %q, not a version", OneLine(out))
}
