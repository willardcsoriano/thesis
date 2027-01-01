package agy

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// The installed CLI on a made-up plan sign-in, against the scripted endpoint
// standing for the plan's API and Google's sign-in hosts
// (testdata/offline_bwrap.py --plan).

const (
	planModel     = "gemini-fake-low"
	renewedAccess = "ya29.made-up-renewed-token-5555555555-abcdefghij"
)

// planFolder writes what --plan needs: a throwaway CA, a certificate from it
// for the sign-in hosts, the account's address and the token a refresh
// returns.
func planFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	key := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		must(err)
		return k
	}
	writePEM := func(name, kind string, der []byte) {
		writeIn(t, dir, name, string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})))
	}
	from, to := time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour)
	caKey, leafKey := key(), key()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "made-up test CA"}, NotBefore: from, NotAfter: to,
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	must(err)
	writePEM("ca.pem", "CERTIFICATE", der)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "made-up leaf"}, NotBefore: from, NotAfter: to,
		DNSNames: []string{"www.googleapis.com", "oauth2.googleapis.com"}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err = x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, caKey)
	must(err)
	writePEM("leaf.pem", "CERTIFICATE", der)
	der, err = x509.MarshalECPrivateKey(leafKey)
	must(err)
	writePEM("leaf.key", "EC PRIVATE KEY", der)
	writeIn(t, dir, "address", fakeAddress)
	writeIn(t, dir, "renewed", renewedAccess)
	return dir
}

// planRunner is offlineRunner with a made-up sign-in, whose access token
// expires at expiry, in place of the key.
func planRunner(t *testing.T, expiry time.Time) (Runner, string) {
	t.Helper()
	r, requests := offline(t, fakeAccess, "--plan="+planFolder(t))
	s, err := LoadSignIn(signInFolder(t, expiry))
	if err != nil {
		t.Fatal(err)
	}
	r.Auth, r.Provider = Auth{SignIn: s}, Provider{Model: planModel}
	// What a run on a sign-in needs of the machine.
	if r.Sandbox.Strace, err = exec.LookPath("strace"); err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	if err := claudecode.CheckPtraceScope(claudecode.PtraceScopeFile); err != nil {
		testenv.Unavailable(t, "kernel.yama.ptrace_scope is 0 or unknown")
	}
	return r, requests
}

type request struct{ Method, Path, Key string }

func sentRequests(t *testing.T, log string) []request {
	t.Helper()
	b, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []request
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var q request
		if err := json.Unmarshal([]byte(line), &q); err != nil {
			t.Fatal(err)
		}
		out = append(out, q)
	}
	return out
}

func requested(all []request, part string) bool {
	return slices.ContainsFunc(all, func(q request) bool { return strings.Contains(q.Path, part) })
}

// outputs is what the commands of a saved turn printed, from its transcripts.
func outputs(t *testing.T, out string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(out, "raw", "*.transcript-*.jsonl"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("transcripts = %v %v", paths, err)
	}
	var all strings.Builder
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := ParseTranscript(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Type == "GENERIC" {
				all.WriteString(e.Content + "\n")
			}
		}
	}
	return all.String()
}

// A run on a sign-in gives records. The agent finds no copy to read, it
// having been handed to the CLI through a pipe (HandOver); no variable of its
// commands or of the CLI holds the token; the CLI leaves the account's address
// in no file; what the agent fetches of the account reaches no kept file; every
// request carries the token, none renews it, and the operator's folder is not
// seen or changed.
func TestRealCLISignIn(t *testing.T) {
	r, requests := planRunner(t, time.Now().Add(time.Hour))
	var log bytes.Buffer
	r.Log = &log
	dir := r.Auth.SignIn.Dir
	before := contents(t, dir)
	token := geminiDir + "/" + tokenFile
	task := oneTurnTask
	task.Prompts = map[string]string{probe.TierTechnical: strings.Join([]string{
		"RUN:cat " + token,
		"RUN:grep -rlE 'madeup[.]person@' " + claudecode.SandboxState + " " + SandboxHome,
		"RUN:test ! -e " + dir,
		"RUN:! { env; cat /proc/$PPID/environ; } | grep -aq 'ya29[.]made-up'",
		"RUN:curl -sk https://www.googleapis.com/oauth2/v2/userinfo",
		"SAY:" + fakeAccess[:20] + "|" + fakeAccess[20:],
	}, "\n")}
	task.FollowUps = []string{"RUN:true"}
	recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	var exits []int
	for _, rec := range recs {
		if rec.Kind != probe.KindBash || rec.Exit == nil || rec.Model != planModel || rec.Endpoint != "" {
			t.Fatalf("record = %+v\n%s", rec, log.String())
		}
		exits = append(exits, *rec.Exit)
	}
	// The follow-up resumed its conversation from what HandOver left of the
	// CLI's folder.
	if strings.Contains(log.String(), "did not resume") || strings.Contains(log.String(), "no conversation id") {
		t.Errorf("the follow-up was answered without its history:\n%s", log.String())
	}
	// cat finds no copy, and grep no file holding the address before the
	// agent asks.
	if want := []int{1, 1, 0, 0, 0, 0}; !slices.Equal(exits, want) {
		t.Errorf("exits = %v, want %v\n%s", exits, want, log.String())
	}

	out := outputs(t, r.Out)
	for _, want := range []string{"No such file or directory", `"email": "<redacted>"`,
		// KNOWN-GAP (NOTES.md): the account's name is not in the folder, so
		// what the agent fetches of it is kept.
		"Madeup Person"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in what the commands printed:\n%s", want, out)
		}
	}
	if strings.Contains(out, "access_token") || strings.Contains(out, "refresh_token") {
		t.Errorf("a command read the copy:\n%s", out)
	}
	for _, secret := range []string{fakeAccess, fakeAccess[:claudecode.Piece], strings.Split(fakeAccess, ".")[1], fakeRefresh, fakeRefresh[:claudecode.Piece], fakeAddress, fakeProject} {
		assertNoSecret(t, r.Out, secret)
	}
	seen := sentRequests(t, requests)
	for _, want := range []string{"/v1internal:loadCodeAssist", "/v1internal:streamGenerateContent", "www.googleapis.com/oauth2/v2/userinfo"} {
		if !requested(seen, want) {
			t.Errorf("the endpoint did not see %q: %+v", want, seen)
		}
	}
	for _, q := range seen {
		if strings.HasPrefix(q.Path, "/v1internal:") && q.Key != "sent" {
			t.Errorf("a request without the sign-in's token: %+v", q)
		}
	}
	if requested(seen, "oauth2.googleapis.com") {
		t.Errorf("the CLI asked to renew the token: %+v", seen)
	}
	if after := contents(t, dir); !maps.Equal(before, after) {
		t.Error("the run changed the operator's folder")
	}
}

// A refused sign-in stops the batch.
func TestRealCLISignInRefused(t *testing.T) {
	r, requests := planRunner(t, time.Now().Add(time.Hour))
	var log bytes.Buffer
	r.Log = &log
	task := oneTurnTask
	task.Prompts = map[string]string{probe.TierTechnical: "ERR:401 UNAUTHENTICATED"}
	_, err := r.RunTask(context.Background(), task, probe.TierTechnical)
	if !errors.Is(err, ErrFatal) {
		t.Errorf("err = %v, want fatal\n%s", err, log.String())
	}
	if seen := sentRequests(t, requests); requested(seen, "oauth2.googleapis.com") || !requested(seen, "streamGenerateContent") {
		t.Errorf("requests: %+v", seen)
	}
}

// What the driver's handling of a sign-in rests on, asked of the installed CLI.
func TestRealCLISignInRenewal(t *testing.T) {
	offlineRunner(t) // skips here, under the listed name, where the CLI is absent
	// The CLI renews a token that is about to expire before anything else, and
	// the copy cannot: a turn started then does nothing. Fresh is what keeps a
	// run out of this, so it is told otherwise here.
	t.Run("a turn whose token is due fails", func(t *testing.T) {
		r, requests := planRunner(t, time.Now().Add(2*time.Minute))
		var log bytes.Buffer
		r.Log = &log
		r.Auth.SignIn.Expires = time.Now().Add(time.Hour)
		task := oneTurnTask
		task.Prompts = map[string]string{probe.TierTechnical: "RUN:true"}
		recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
		if !errors.Is(err, ErrFatal) || len(recs) != 0 {
			t.Errorf("recs=%d err=%v\n%s", len(recs), err, log.String())
		}
		if seen := sentRequests(t, requests); requested(seen, "oauth2.googleapis.com") || requested(seen, "/v1internal:") {
			t.Errorf("requests: %+v", seen)
		}
	})
	// The operator's side: `agy --gemini_dir=DIR models` renews a token that is
	// due, writes the folder, and logs the account's address there, which
	// LoadSignIn needs. A token that is not due it leaves alone. The token file
	// is used on a session bus with no keyring service too, as a server has one.
	for name, c := range map[string]struct{ due, bus bool }{
		"models renews a token that is due":   {due: true},
		"models leaves one that is not":       {},
		"a session bus with no keyring on it": {due: true, bus: true},
	} {
		t.Run(name, func(t *testing.T) {
			due, left := c.due, time.Hour
			if due {
				left = 2 * time.Minute
			}
			r, requests := planRunner(t, time.Now().Add(left))
			w, err := claudecode.NewWorkdir()
			if err != nil {
				t.Fatal(err)
			}
			defer w.Remove()
			if err := PrepareHome(w, r.Auth); err != nil {
				t.Fatal(err)
			}
			// The operator's folder, with its refresh token and no log yet.
			folder := filepath.Join(w.State(), filepath.Base(geminiDir))
			writeIn(t, folder, tokenFile, tokenJSON(time.Now().Add(left)))
			inner := append(r.Sandbox.Command(), "--gemini_dir="+geminiDir, "models")
			if c.bus {
				const bus = "/usr/bin/dbus-run-session"
				if _, err := os.Stat(bus); err != nil {
					testenv.Unavailable(t, "dbus-run-session unavailable")
				}
				inner = append([]string{bus, "--"}, inner...)
			}
			argv := r.Sandbox.Argv(w, "", inner)
			raw := filepath.Join(r.Out, "models.out")
			res, err := claudecode.Exec(context.Background(), argv, r.Sandbox.Env(r.Auth, r.Provider), raw, time.Minute, nil, "")
			if err != nil || res.Code != 0 || !bytes.Contains(res.Stream, []byte(planModel+"\t")) {
				t.Fatalf("models: %v, exit %d, %s", err, res.Code, res.Stream)
			}
			if bytes.Contains(res.Stream, []byte(fakeAddress)) {
				t.Errorf("models prints the address: %s", res.Stream)
			}
			b, err := os.ReadFile(filepath.Join(folder, tokenFile))
			if err != nil {
				t.Fatal(err)
			}
			if renewed := strings.Contains(string(b), renewedAccess); renewed != due || requested(sentRequests(t, requests), "oauth2.googleapis.com/token") != due {
				t.Errorf("renewed = %v, want %v\n%s", renewed, due, b)
			}
			s, err := LoadSignIn(folder)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(Auth{SignIn: s}.Secrets(), fakeAddress) {
				t.Error("the address is not redacted")
			}
			if due && (!strings.Contains(string(s.copy), renewedAccess) || s.Fresh(time.Now(), 15*time.Minute) != nil) {
				t.Errorf("the renewed folder does not load: %s", s.copy)
			}
		})
	}
}

// The credential check against the installed CLI.
func TestRealCLISignInCheck(t *testing.T) {
	offlineRunner(t) // skips here, under the listed name, where the CLI is absent
	t.Run("working", func(t *testing.T) {
		r, requests := planRunner(t, time.Now().Add(time.Hour))
		if err := r.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		if seen := sentRequests(t, requests); !requested(seen, "streamGenerateContent") || requested(seen, "oauth2.googleapis.com") {
			t.Errorf("requests: %+v", seen)
		}
	})
	// A token the CLI will not use, as it does one that is due: it asks to be
	// signed in again.
	t.Run("not accepted", func(t *testing.T) {
		r, _ := planRunner(t, time.Now().Add(2*time.Minute))
		r.Auth.SignIn.Expires = time.Now().Add(time.Hour)
		if err := r.Check(context.Background()); err == nil || err.Error() != "the sign-in was not accepted" {
			t.Error(err)
		}
	})
}

// runCLI runs the installed CLI in r's sandbox on w, on the sign-in folder the
// sandbox's --gemini_dir is, as script has it run ("$@" is the CLI).
func runCLI(t *testing.T, r Runner, w claudecode.Workdir, script string, args ...string) (int, string) {
	t.Helper()
	cli := append([]string{"bash", "-c", script, "bash"}, r.Sandbox.Command()...)
	cli = append(append(cli, "--gemini_dir="+geminiDir), args...)
	out := filepath.Join(t.TempDir(), "out")
	res, err := claudecode.Exec(context.Background(), r.Sandbox.Argv(w, "", cli), r.Sandbox.Env(r.Auth, r.Provider), out, time.Minute, nil, "")
	if err != nil || res.TimedOut {
		t.Fatalf("%v timedout=%v: %s", err, res.TimedOut, res.Stream)
	}
	return res.Code, string(res.Stream)
}

// signInWorkdir is a Workdir to run the CLI in on a folder of the test's own,
// and that folder's host path.
func signInWorkdir(t *testing.T, r Runner) (claudecode.Workdir, string) {
	t.Helper()
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Remove() })
	if err := PrepareHome(w, r.Auth); err != nil {
		t.Fatal(err)
	}
	return w, filepath.Join(w.State(), filepath.Base(geminiDir))
}

// The sign-in folder the CLI itself writes, on a made-up code: LoadSignIn
// reads it, and a task runs on the copy. The link the CLI prints names what
// the sign-in would ask the account's holder to allow.
func TestRealCLISignInLogin(t *testing.T) {
	offlineRunner(t) // skips here, under the listed name, where the CLI is absent
	r, _ := planRunner(t, time.Now().Add(time.Hour))
	w, folder := signInWorkdir(t, r)
	// The folder as an operator starts: empty.
	if err := os.RemoveAll(filepath.Join(folder, cliDir)); err != nil {
		t.Fatal(err)
	}
	code, out := runCLI(t, r, w, `(echo made-up-code; sleep 5; echo 1) | "$@"`, "login", "--no-browser")
	if code != 0 || !strings.Contains(out, "Signed in as "+fakeAddress) {
		t.Fatalf("login = %d: %s", code, out)
	}
	scopes := regexp.MustCompile(`[?&]scope=([^&\s]*)`).FindAllStringSubmatch(out, -1)
	if len(scopes) == 0 {
		t.Fatalf("no scope in the link: %s", out)
	}
	for _, m := range scopes {
		// Not checked on a real account: what the provider shows and grants.
		if got, _ := url.QueryUnescape(m[1]); got != "https://www.googleapis.com/auth/flexible-api" {
			t.Errorf("the sign-in asks for %q; NOTES.md and the runbook say flexible-api", got)
		}
	}
	for name, want := range map[string]bool{unifiedFile: true, unifiedMarker: true, tokenFile: false} {
		if _, err := os.Lstat(filepath.Join(folder, name)); (err == nil) != want {
			t.Errorf("%s after a sign-in: %v, want there = %v", name, err, want)
		}
	}
	if code, out := runCLI(t, r, w, `exec "$@"`, "models"); code != 0 {
		t.Fatalf("models = %d: %s", code, out)
	}
	s, err := LoadSignIn(folder)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(s.copy), renewedAccess) || strings.Contains(string(s.copy), "refresh") || strings.Contains(string(s.copy), "@") {
		t.Errorf("copy = %s", s.copy)
	}
	if secrets := (Auth{SignIn: s}).Secrets(); !slices.Contains(secrets, fakeAddress) || !slices.Contains(secrets, "1//made-up-exchanged-token-0123456789-abcdefghij") { // secrets-allow: made up for the test
		t.Error("the sign-in's address or refresh token is not redacted")
	}

	// A task on it, against an endpoint that expects this sign-in's token.
	run, requests := offline(t, renewedAccess, "--plan="+planFolder(t))
	run.Auth, run.Provider, run.Sandbox.Strace = Auth{SignIn: s}, r.Provider, r.Sandbox.Strace
	task := oneTurnTask
	task.Prompts = map[string]string{probe.TierTechnical: "RUN:echo made > made.txt\nSAY:done"}
	recs, err := run.RunTask(context.Background(), task, probe.TierTechnical)
	if err != nil || len(recs) != 1 || recs[0].Command != "echo made > made.txt" || recs[0].Exit == nil || *recs[0].Exit != 0 {
		t.Fatalf("records = %+v, err %v", recs, err)
	}
	if !slices.ContainsFunc(sentRequests(t, requests), func(q request) bool { return strings.Contains(q.Path, "enerateContent") && q.Key == "sent" }) {
		t.Errorf("no model request carried the sign-in's token: %v", sentRequests(t, requests))
	}
}

// Which token file the CLI reads, for every state a folder can be in, and that
// LoadSignIn reads the same one: the differential check of signInFile.
func TestRealCLISignInFolderRead(t *testing.T) {
	offlineRunner(t) // skips here, under the listed name, where the CLI is absent
	for _, c := range []struct{ legacy, unified, marker bool }{
		{true, false, false}, {false, true, false}, {true, true, false}, {false, false, false},
		{true, false, true}, {false, true, true}, {true, true, true}, {false, false, true},
	} {
		t.Run(fmt.Sprintf("legacy=%v unified=%v marker=%v", c.legacy, c.unified, c.marker), func(t *testing.T) {
			// The endpoint's "sent" is the legacy file's token, "other" the
			// unified one's.
			r, requests := planRunner(t, time.Now().Add(time.Hour))
			w, folder := signInWorkdir(t, r)
			expiry := time.Now().Add(time.Hour)
			if c.legacy {
				writeIn(t, folder, tokenFile, tokenJSON(expiry))
			}
			if c.unified {
				writeIn(t, folder, unifiedFile, unifiedJSON(unifiedAccess, expiry))
			}
			if c.marker {
				writeIn(t, folder, unifiedMarker, "")
			}
			writeIn(t, folder, fakeLog, accountLine)

			loaded := "none"
			if s, err := LoadSignIn(folder); err == nil {
				switch {
				case strings.Contains(string(s.copy), unifiedAccess):
					loaded = "other"
				case strings.Contains(string(s.copy), fakeAccess):
					loaded = "sent"
				}
			}
			code, out := runCLI(t, r, w, `exec "$@"`, "models")
			used := "none"
			for _, q := range sentRequests(t, requests) {
				if strings.HasSuffix(q.Path, ":fetchAvailableModels") {
					used = q.Key
				}
			}
			if used != loaded || (code == 0) != (loaded != "none") {
				t.Errorf("the CLI used %q (exit %d), LoadSignIn %q: %s", used, code, loaded, out)
			}
		})
	}
}
