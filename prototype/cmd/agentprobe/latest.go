package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

// Where "pins -latest" asks. Tests point these at a stand-in.
var (
	npmRegistry = "https://registry.npmjs.org"
	githubAPI   = "https://api.github.com"
)

// A version as every pin has one. An answer of any other shape, a pre-release
// among them, is refused and not compared.
var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// latestLimit bounds an answer. Each is a few kilobytes of metadata.
const latestLimit = 4 << 20

// latestPins is "agentprobe pins -latest", the check the study's freeze runs
// (docs/agent-study-runbook.md): one line per tool, tab-separated: its command
// name, the pinned version, the newest one published or "-", and "newest",
// "differs" or why the lookup failed. The exit status is 0 only when every
// line says "newest". Node is left out: it runs the tools and is not one.
//
// It makes one plain GET per tool for public release data, and sends nothing
// of this project or machine.
func latestPins(ctx context.Context, stdout, stderr io.Writer) int {
	client := &http.Client{
		Timeout: 30 * time.Second,
		// A release list that has moved is looked at by a person.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	code := 0
	for _, p := range pins {
		var url, field string
		switch {
		case p.npm != "":
			url, field = npmRegistry+"/"+p.npm+"/latest", "version"
		case p.releases != "":
			// GitHub's "latest" leaves out drafts and pre-releases.
			url, field = githubAPI+"/repos/"+p.releases+"/releases/latest", "tag_name"
		default:
			continue
		}
		newest, err := newestAt(ctx, client, url, field)
		state := "newest"
		switch {
		case err != nil:
			newest, state, code = "-", "lookup failed: "+err.Error(), 1
		case newest != p.version:
			state, code = "differs", 1
		}
		if _, err := fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", p.name, p.version, newest, state); err != nil {
			fmt.Fprintln(stderr, "agentprobe:", err)
			return 1
		}
	}
	return code
}

// newestAt is the version the JSON object at url holds under field.
func newestAt(ctx context.Context, client *http.Client, url, field string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "version-check")
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, latestLimit+1))
	if err != nil {
		return "", err
	}
	if len(body) > latestLimit {
		return "", errors.New("the answer is too large")
	}
	var answer map[string]any
	if err := json.Unmarshal(body, &answer); err != nil {
		return "", errors.New("the answer is not a JSON object")
	}
	v, ok := answer[field].(string)
	if !ok || !versionRE.MatchString(v) {
		// Quoted and cut short: it is a stranger's text on a terminal.
		return "", fmt.Errorf("%q is %.40q, not a version like 1.2.3", field, fmt.Sprint(answer[field]))
	}
	return v, nil
}
