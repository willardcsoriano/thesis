package agy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// Every value of a sign-in here is made up.
const (
	fakeAccess  = "ya29.made-up-access-token-0123456789-abcdefghijklmnopqrstuvwxyz-0123456789"
	fakeRefresh = "1//made-up-refresh-token-9876543210-zyxwvutsrqponmlkjihgfedcba-9876543210"
	fakeAddress = "madeup.person@example.invalid"
	fakeProject = "made-up-project-424242"
)

const accountLine = "I1231 00:00:00.000000       1 server_oauth.go:224] applyAuthResult: email=" + fakeAddress + ", authMethod=consumer, quotaProject=\n"

const fakeLog = "antigravity-cli/log/cli-20261231_000000.log"

func writeIn(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func tokenJSON(expiry time.Time) string {
	return fmt.Sprintf(`{"token":{"access_token":%q,"token_type":"Bearer","refresh_token":%q,"expiry":%q},"auth_method":"consumer"}`,
		fakeAccess, fakeRefresh, expiry.Format(time.RFC3339Nano))
}

// signInFolder is a --gemini_dir folder as the CLI leaves it after a plan
// sign-in whose access token expires at expiry.
func signInFolder(t *testing.T, expiry time.Time) string {
	t.Helper()
	dir := t.TempDir()
	writeIn(t, dir, tokenFile, tokenJSON(expiry))
	writeIn(t, dir, fakeLog, accountLine)
	writeIn(t, dir, "antigravity-cli/cache/default_project_id.txt", fakeProject+"\n")
	return dir
}

const (
	unifiedAccess = "ya29.made-up-unified-token-1234567890-abcdefghijklmnopqrstuvwxyz"
	unifiedEmail  = "unified.person@example.invalid"
)

// unifiedJSON is a token file as 1.6.7 signs in to (TestRealCLISignInLogin).
func unifiedJSON(access string, expiry time.Time) string {
	return fmt.Sprintf(`{"token":{"access_token":%q,"token_type":"Bearer","refresh_token":%q,"expiry":%q},"auth_method":"consumer","unified":true,"id_token_email":%q,"tier_display_name":"g1-pro-tier"}`,
		access, fakeRefresh, expiry.Format(time.RFC3339Nano), unifiedEmail)
}

// The folder holds either token file or both, with or without the marker that
// says which of them the CLI reads (TestRealCLISignInFolderRead checks this
// table against the CLI).
func TestLoadSignInReadsTheFileTheCLIReads(t *testing.T) {
	expiry := time.Now().Add(time.Hour)
	for _, c := range []struct {
		legacy, unified, marker bool
		want                    string // "" is a refusal
	}{
		{legacy: true, want: fakeAccess},
		{unified: true, marker: true, want: unifiedAccess},
		{legacy: true, unified: true, want: fakeAccess},
		{legacy: true, unified: true, marker: true, want: unifiedAccess},
		{unified: true},
		{legacy: true, marker: true},
		{marker: true},
		{},
	} {
		dir := signInFolder(t, expiry)
		if !c.legacy {
			os.Remove(filepath.Join(dir, tokenFile))
		}
		if c.unified {
			writeIn(t, dir, unifiedFile, unifiedJSON(unifiedAccess, expiry))
		}
		if c.marker {
			writeIn(t, dir, unifiedMarker, "")
		}
		s, err := LoadSignIn(dir)
		if c.want == "" {
			if err == nil || strings.Contains(err.Error(), "ya29.") {
				t.Errorf("%+v: %v, want a refusal that quotes no token", c, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%+v: %v", c, err)
			continue
		}
		want := `{"token":{"access_token":"` + c.want + `","token_type":"Bearer","expiry":"` + expiry.Format(time.RFC3339Nano) + `"},"auth_method":"consumer"}`
		if string(s.copy) != want {
			t.Errorf("%+v: copy = %s\nwant %s", c, s.copy, want)
		}
		if got := slices.Contains(Auth{SignIn: s}.Secrets(), unifiedEmail); got != (c.want == unifiedAccess) {
			t.Errorf("%+v: the address in the token file redacted = %v", c, got)
		}
	}
}

func testSignIn(t *testing.T) *SignIn {
	t.Helper()
	s, err := LoadSignIn(signInFolder(t, time.Now().Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// contents is every file under dir, by name.
func contents(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = string(b)
		return err
	})
	if err != nil || len(out) == 0 {
		t.Fatalf("walked %d files: %v", len(out), err)
	}
	return out
}

func TestLoadSignInCopiesTheAccessTokenAlone(t *testing.T) {
	seg := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	claims := map[string]any{"email": "other.address@example.invalid", "sub": "100000000000000000001", "name": "Made Up Person", "aud": "not-an-id-or-address"}
	id := seg(map[string]any{"alg": "none"}) + "." + seg(claims) + ".bWFkZS11cC1zaWduYXR1cmU"
	expiry := time.Date(2031, 2, 3, 4, 5, 6, 789000000, time.FixedZone("", 8*3600))
	dir := signInFolder(t, expiry)
	writeIn(t, dir, tokenFile, `{"token":{"access_token":"`+fakeAccess+`","token_type":"Bearer","refresh_token":"`+fakeRefresh+
		`","expiry":"`+expiry.Format(time.RFC3339Nano)+`","unknown":"made-up-unknown-field"},"auth_method":"consumer","id_token":"`+id+`","other":"made-up-other-field"}`)
	before := contents(t, dir)
	s, err := LoadSignIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"token":{"access_token":"` + fakeAccess + `","token_type":"Bearer","expiry":"2031-02-03T04:05:06.789+08:00"},"auth_method":"consumer"}`
	if string(s.copy) != want {
		t.Errorf("copy = %s\nwant   %s", s.copy, want)
	}
	if !s.Expires.Equal(expiry) || s.Dir != dir {
		t.Errorf("expires %v in %s", s.Expires, s.Dir)
	}
	secrets := Auth{SignIn: s}.Secrets()
	for _, want := range []string{
		fakeAccess, fakeRefresh, id, fakeAddress, fakeProject,
		"other.address@example.invalid", "100000000000000000001", "Made Up Person",
		fakeAccess[:claudecode.Piece], fakeAccess[len(fakeAccess)-claudecode.Piece:], fakeRefresh[:claudecode.Piece],
		strings.Split(fakeAccess, ".")[1], strings.Split(id, ".")[1],
	} {
		if !slices.Contains(secrets, want) {
			t.Errorf("%q is not redacted", want)
		}
	}
	if slices.Contains(secrets, "not-an-id-or-address") {
		t.Error("a claim that names nobody is redacted")
	}
	if after := contents(t, dir); !maps.Equal(before, after) {
		t.Error("loading changed the folder")
	}
}

func TestLoadSignInTakesWhatItCanVouchFor(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, dir string){
		"no refresh token": func(t *testing.T, dir string) {
			writeIn(t, dir, tokenFile, strings.Replace(tokenJSON(time.Now().Add(time.Hour)), `"refresh_token":"`+fakeRefresh+`",`, "", 1))
		},
		"a token file linked inside the folder": func(t *testing.T, dir string) {
			writeIn(t, dir, "kept", tokenJSON(time.Now().Add(time.Hour)))
			os.Remove(filepath.Join(dir, tokenFile))
			if err := os.Symlink("../kept", filepath.Join(dir, tokenFile)); err != nil {
				t.Fatal(err)
			}
		},
		"the account on the other of the two lines": func(t *testing.T, dir string) {
			writeIn(t, dir, fakeLog, "I1231 ] OAuth: authenticated successfully as "+fakeAddress+"\n")
		},
		"the account in one log of several": func(t *testing.T, dir string) {
			writeIn(t, dir, "antigravity-cli/log/cli-20261230_000000.log", "nothing here\n")
		},
		"no project": func(t *testing.T, dir string) { os.RemoveAll(filepath.Join(dir, "antigravity-cli/cache")) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := signInFolder(t, time.Now().Add(time.Hour))
			change(t, dir)
			s, err := LoadSignIn(dir)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(Auth{SignIn: s}.Secrets(), fakeAddress) || strings.Contains(string(s.copy), "refresh") {
				t.Errorf("copy = %s", s.copy)
			}
		})
	}
	// A folder reached through a link is the folder the link leads to.
	dir := signInFolder(t, time.Now().Add(time.Hour))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if s, err := LoadSignIn(link); err != nil || s.Dir != dir {
		t.Errorf("through a link: %v %v", s, err)
	}
}

func TestLoadSignInRefuses(t *testing.T) {
	good := tokenJSON(time.Now().Add(time.Hour))
	replace := func(old, new string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			if !strings.Contains(good, old) {
				t.Fatalf("%q is not in the token file", old)
			}
			writeIn(t, dir, tokenFile, strings.Replace(good, old, new, 1))
		}
	}
	file := func(content string) func(*testing.T, string) {
		return func(t *testing.T, dir string) { writeIn(t, dir, tokenFile, content) }
	}
	// outside moves name out of the folder and leaves a link to it.
	outside := func(name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			to := filepath.Join(t.TempDir(), "moved")
			if err := os.Rename(filepath.Join(dir, name), to); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	remove := func(name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, tc := range map[string]struct {
		change func(t *testing.T, dir string)
		want   string
	}{
		"no token file":            {remove(tokenFile), "no plan sign-in"},
		"a link out of the folder": {outside(tokenFile), "link out of the folder"},
		"a folder linked out":      {outside("antigravity-cli"), "link out of the folder"},
		"a folder for a file": {func(t *testing.T, dir string) {
			remove(tokenFile)(t, dir)
			if err := os.Mkdir(filepath.Join(dir, tokenFile), 0o700); err != nil {
				t.Fatal(err)
			}
		}, "not a token file"},
		"a pipe": {func(t *testing.T, dir string) {
			remove(tokenFile)(t, dir)
			if err := syscall.Mkfifo(filepath.Join(dir, tokenFile), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "not a token file"},
		"too large":               {file(good + strings.Repeat(" ", maxToken)), "not a token file"},
		"not JSON":                {file(fakeAccess), "not a JSON object"},
		"a JSON list":             {file("[" + good + "]"), "not a JSON object"},
		"a JSON null":             {file("null"), "no token"},
		"no token":                {file(`{"auth_method":"consumer"}`), "no token"},
		"another sign-in":         {replace(`"auth_method":"consumer"`, `"auth_method":"`+fakeAccess+`"`), "auth_method"},
		"another token type":      {replace(`"Bearer"`, `"`+fakeRefresh+`"`), "token_type"},
		"no access token":         {replace(`"access_token":"`+fakeAccess+`",`, ""), "access_token is not set"},
		"a short access token":    {replace(fakeAccess, "short77"), "access_token is shorter"},
		"a pasted newline":        {replace(fakeAccess, fakeAccess+`\n`), "access_token holds"},
		"a space":                 {replace(fakeRefresh, fakeRefresh+" x"), "refresh_token holds"},
		"a quote in the ID token": {replace(`"auth_method"`, `"id_token":"`+fakeAccess+`\"","auth_method"`), "id_token holds"},
		"no expiry":               {replace(`"expiry"`, `"was"`), "expiry is not a time"},
		"an expiry that is not":   {replace(`"expiry":"`, `"expiry":"`+fakeAccess), "expiry is not a time"},
		"no logs":                 {remove("antigravity-cli/log"), "name no signed-in account"},
		"an address on no account line": {func(t *testing.T, dir string) {
			writeIn(t, dir, fakeLog, "write to "+fakeAddress+" for help\n")
		}, "name no signed-in account"},
		"logs linked out":  {outside("antigravity-cli/log"), "name no signed-in account"},
		"a log linked out": {outside(fakeLog), "name no signed-in account"},
		"a log that is a pipe": {func(t *testing.T, dir string) {
			remove(fakeLog)(t, dir)
			if err := syscall.Mkfifo(filepath.Join(dir, fakeLog), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "name no signed-in account"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := signInFolder(t, time.Now().Add(time.Hour))
			tc.change(t, dir)
			done := make(chan struct{})
			var s *SignIn
			var err error
			go func() { s, err = LoadSignIn(dir); close(done) }()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("LoadSignIn hangs")
			}
			if s != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, %v, want an error with %q", s, err, tc.want)
			}
			for _, v := range []string{fakeAccess, fakeRefresh, fakeAddress, "short77"} {
				if strings.Contains(err.Error(), v) {
					t.Errorf("the error quotes a file: %v", err)
				}
			}
		})
	}
	for name, dir := range map[string]string{"no folder": filepath.Join(t.TempDir(), "absent"), "the root": "/"} {
		if s, err := LoadSignIn(dir); s != nil || err == nil || !strings.Contains(err.Error(), "the sign-in folder") {
			t.Errorf("%s: %v %v", name, s, err)
		}
	}
}

// A turn starts only when the token outlives it and the CLI's renewal window.
func TestSignInFresh(t *testing.T) {
	expires := time.Date(2031, 1, 1, 12, 0, 0, 0, time.UTC)
	s := &SignIn{Dir: "/made up/dir", Expires: expires}
	turn := 15 * time.Minute
	last := expires.Add(-turn - refreshWindow) // 11:40:00
	for name, tc := range map[string]struct {
		now  time.Time
		turn time.Duration
		ok   bool
	}{
		"long before":           {expires.Add(-time.Hour), turn, true},
		"at the last second":    {last, turn, true},
		"one second later":      {last.Add(time.Second), turn, false},
		"one nanosecond later":  {last.Add(1), turn, false},
		"inside the window":     {expires.Add(-time.Minute), time.Second, false},
		"expired":               {expires.Add(time.Hour), turn, false},
		"no turn limit":         {expires.Add(-time.Hour), 0, false},
		"a negative turn limit": {expires.Add(-time.Hour), -time.Minute, false},
	} {
		err := s.Fresh(tc.now, tc.turn)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil {
			for _, want := range []string{"2031-01-01T12:00:00Z", "agy '--gemini_dir=/made up/dir' models"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s: %v does not say %q", name, err, want)
				}
			}
		}
	}
}

func TestRunTaskRefusesAStaleSignIn(t *testing.T) {
	r := testRunner(t, tracedSandbox(t, "#!/bin/sh\necho ran\n"))
	s := testSignIn(t)
	s.Expires = time.Now().Add(r.TurnTimeout) // within the renewal window of the turn's end
	r.Auth, r.Provider = Auth{SignIn: s}, Provider{Model: "fake-model"}
	recs, err := r.RunTask(context.Background(), oneTurnTask, probe.TierTechnical)
	if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), "the sign-in's access token expires") || len(recs) != 0 {
		t.Errorf("recs=%d err=%v", len(recs), err)
	}
	if raw, _ := os.ReadDir(filepath.Join(r.Out, "raw")); len(raw) != 0 {
		t.Errorf("the CLI was started: %v", raw)
	}
}

func TestRunTaskRefusesASignInElsewhere(t *testing.T) {
	s := testSignIn(t)
	for name, tc := range map[string]struct {
		auth Auth
		p    Provider
		want string
	}{
		"a base URL": {Auth{SignIn: s}, Provider{BaseURL: "https://api.example.invalid", Model: "m"}, "-base-url goes with a provider key"},
		"and a key":  {Auth{Key: fakeKey, SignIn: s}, Provider{Model: "m"}, "both a provider key and a sign-in"},
	} {
		r := testRunner(t, testSandbox(t, ""))
		r.Auth, r.Provider = tc.auth, tc.p
		if _, err := r.RunTask(context.Background(), oneTurnTask, probe.TierTechnical); !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestArgvHidesTheSignInFolder(t *testing.T) {
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Remove()
	r := testRunner(t, testSandbox(t, ""))
	s := testSignIn(t)
	// A test's folders are under /tmp, hidden whole. This one is not, and Plan
	// writes nothing into it.
	s.Dir = "/usr/share/man"
	r.Auth, r.Provider = Auth{SignIn: s}, Provider{Model: "fake-model"}
	r.Out = "/usr/share/doc"
	turns, err := r.Plan(loadTiny(t), probe.TierNovice, w)
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range turns {
		argv := strings.Join(turn.Argv, " ")
		for _, want := range []string{"--tmpfs /usr/share/man ", "--tmpfs /usr/share/doc ", "/run/agentprobe/agy --log-file /dev/null --gemini_dir="} {
			if !strings.Contains(argv, want) {
				t.Errorf("turn %d: no %q in %s", turn.N, want, argv)
			}
		}
		if strings.Contains(argv, fakeAccess) {
			t.Error("the token is on a command line")
		}
	}
	// With a key the CLI keeps its log.
	r.Auth = Auth{Key: fakeKey}
	turns, err = r.Plan(loadTiny(t), probe.TierNovice, w)
	if err != nil || strings.Contains(strings.Join(turns[0].Argv, " "), "--log-file") {
		t.Errorf("%v %v", turns, err)
	}
}

func TestPrepareHomeWritesNoCopy(t *testing.T) {
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Remove()
	s := testSignIn(t)
	if err := PrepareHome(w, Auth{SignIn: s}); err != nil {
		t.Fatal(err)
	}
	// The copy is HandOver's, never a file. No settings.json: the CLI needs
	// none with a sign-in, and one naming a provider would turn the sign-in
	// off.
	err = filepath.WalkDir(w.State(), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("the state folder holds %s, want no file", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(w.State(), "gemini", "antigravity-cli")); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Errorf("the CLI's folder: %v %v", fi, err)
	}
}

// Check's answer for what a CLI can do, each in this package's own words.
// Every address in every log is redacted, not the first of a file, and the
// account's line counts whichever file holds it. A log is read to maxLog and
// no further.
func TestLoggedAddresses(t *testing.T) {
	const second, third, far = "second@example.invalid", "third@example.invalid", "far@example.invalid"
	dir := t.TempDir()
	writeIn(t, dir, "antigravity-cli/log/a.log", accountLine+"seen "+second+"\n")
	writeIn(t, dir, "antigravity-cli/log/b.log", "seen "+third+"\n"+strings.Repeat("x", maxLog)+" "+far+"\n")
	all, known := loggedAddresses(dir)
	if want := []string{fakeAddress, second, third}; !known || !slices.Equal(all, want) {
		t.Errorf("addresses %q, known %v; want %q, known", all, known, want)
	}
}

// inside is the guard against a link out of the sign-in folder, its parent
// included.
func TestInside(t *testing.T) {
	for path, want := range map[string]bool{
		"/a/b": true, "/a/b/c": true, "/a/b/..c": true,
		"/a": false, "/": false, "/a/bc": false, "/a/c/b": false,
	} {
		if got := inside("/a/b", path); got != want {
			t.Errorf("inside(/a/b, %s) = %v", path, got)
		}
	}
}

func TestCheck(t *testing.T) {
	const begun = `echo '{"event":"init","conversation_id":"c"}'` + "\n"
	const done = `echo '{"event":"result","result":{"status":"SUCCESS"}}'` + "\n"
	failed := func(stderr string) string {
		return begun + `echo '{"event":"result","result":{"status":"ERROR","error":"words from an endpoint"}}'` + "\n" +
			`echo '` + stderr + `' >&2` + "\nexit 3\n"
	}
	for name, tc := range map[string]struct {
		script, want string
	}{
		"a turn that finishes":          {begun + done, ""},
		"a turn after a failed request": {begun + `echo 'AGY_ERROR: {"error_code":429}' >&2` + "\n" + done, ""},
		"refused":                       {failed(`AGY_ERROR: {"error_code":401,"short_error":"words from an endpoint"}`), "the credential was refused"},
		"the usage limit":               {failed(`AGY_ERROR: {"error_code":429}`), "the usage limit is reached"},
		"the provider failing":          {failed(`AGY_ERROR: {"error_code":503}`), "HTTP 503"},
		"a failure unnamed":             {failed("something else"), "the CLI reported that the request failed"},
		"signed out":                    {`echo "Error: authentication required. Run 'agy login' or 'agy' to log in, then retry." >&2` + "\nexit 1\n", "the sign-in was not accepted"},
		"nothing at all":                {"exit 7\n", "without finishing the turn (exit 7)"},
		"signed out mid-turn":           {begun + `echo 'Error: authentication required.' >&2` + "\nexit 1\n", "without finishing the turn (exit 1)"},
		"another word on signing in":    {`echo 'Error: authentication cache cleared' >&2` + "\nexit 1\n", "without finishing the turn (exit 1)"},
		"half a turn":                   {begun, "without finishing the turn (exit 0)"},
		"no answer":                     {begun + "sleep 30\n", "no answer within 3s"},
	} {
		t.Run(name, func(t *testing.T) {
			r := testRunner(t, realSandbox(t, "#!/bin/sh\n"+tc.script))
			r.Auth, r.Provider, r.TurnTimeout, r.Out = Auth{SignIn: testSignIn(t)}, Provider{Model: "fake-model"}, 3*time.Second, ""
			err := r.Check(context.Background())
			switch {
			case tc.want == "" && err != nil:
				t.Error(err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("err = %v, want %q", err, tc.want)
			case err != nil && strings.Contains(err.Error(), "words from"):
				t.Errorf("the error repeats the CLI: %v", err)
			}
		})
	}
	t.Run("interrupted", func(t *testing.T) {
		r := testRunner(t, realSandbox(t, "#!/bin/sh\nsleep 30\n"))
		r.Auth, r.Provider = Auth{SignIn: testSignIn(t)}, Provider{Model: "fake-model"}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := r.Check(ctx); err == nil || !strings.Contains(err.Error(), "interrupted") {
			t.Error(err)
		}
	})
	t.Run("a stale sign-in", func(t *testing.T) {
		r := testRunner(t, realSandbox(t, "#!/bin/sh\n"+begun+done))
		s := testSignIn(t)
		s.Expires = time.Now().Add(r.TurnTimeout)
		r.Auth, r.Provider = Auth{SignIn: s}, Provider{Model: "fake-model"}
		if err := r.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "too soon") {
			t.Error(err)
		}
	})
}
