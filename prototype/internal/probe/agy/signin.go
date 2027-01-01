package agy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"synapseos/internal/probe/claudecode"
)

// The plan sign-in (NOTES.md, "Plan sign-in"): the operator signs the CLI in
// to a folder of its own, and each task gets a copy of its access token alone.

// Where the CLI keeps a plan sign-in, under its --gemini_dir, on a machine
// with no keyring. 1.6.7 signs in to unifiedFile and leaves an empty
// unifiedMarker beside it; it reads unifiedFile when the marker is there and
// tokenFile when it is not, never both (TestRealCLISignInFolderRead). The
// sandbox's copy is always at tokenFile, and HandOver removes the marker, so
// a turn has one path to hand the token over on.
const (
	tokenFile     = "antigravity-cli/antigravity-oauth-token"
	unifiedFile   = tokenFile + "-unified"
	unifiedMarker = unifiedFile + "-session"
)

// signInFile is the one of the token files the CLI would read in abs.
func signInFile(abs string) (string, error) {
	switch _, err := os.Lstat(filepath.Join(abs, unifiedMarker)); {
	case err == nil:
		return unifiedFile, nil
	case errors.Is(err, fs.ErrNotExist):
		return tokenFile, nil
	default:
		return "", err
	}
}

// refreshWindow is how close to its expiry an access token may be before the
// CLI asks for a new one, before anything else and on every start. The
// sandbox cannot get one (the copy has no refresh token), so a turn starts
// only when the token outlives the turn's time limit by this much. Observed
// with 1.6.7: it asked with 299 s left and not with 330 s left.
const refreshWindow = 5 * time.Minute

// The most read of the token file, and of each of the CLI's logs.
const (
	maxToken = 64 << 10
	maxLog   = 1 << 20
)

const emailPattern = `[A-Za-z0-9._%+-]+@[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?\.[A-Za-z]{2,}`

var (
	emailRE = regexp.MustCompile(emailPattern)
	// accountRE is the two lines the CLI logs the signed-in account on.
	accountRE = regexp.MustCompile(`(?:applyAuthResult: email=|authenticated successfully as )` + emailPattern)
)

// SignIn is a plan sign-in as a run gets it: the access token of the
// operator's folder, without the refresh token.
type SignIn struct {
	Dir     string    // the operator's --gemini_dir folder, symlinks resolved; hidden from the sandbox
	Expires time.Time // the expiry the CLI wrote beside the access token
	copy    []byte    // what the sandbox's token file holds
	secrets []string
	// revocable is what Revoke sends to the provider: the token that renews
	// the sign-in first, where the folder holds one, then the access token.
	// Nothing else reads it, and it never enters the sandbox.
	revocable []namedToken
}

type namedToken struct{ name, value string }

// Fresh refuses a sign-in whose access token would be due for renewal before
// a turn of the given length ends.
func (s *SignIn) Fresh(now time.Time, turn time.Duration) error {
	if left := s.Expires.Sub(now); turn <= 0 || left < turn+refreshWindow {
		return fmt.Errorf("the sign-in's access token expires %s, too soon for a turn of up to %s plus %s, and the sandbox cannot renew it. The CLI renews it only in its last %s or after: then run `%s` on this machine, and run the tasks that are left (NOTES.md, \"Plan sign-in\")",
			s.Expires.UTC().Format(time.RFC3339), turn, refreshWindow, refreshWindow, modelsCommand(s.Dir))
	}
	return nil
}

// modelsCommand is the command that lists the plan's models from a sign-in
// folder, renewing the folder's access token when it is due.
func modelsCommand(dir string) string {
	return claudecode.ShellQuote([]string{"agy", "--gemini_dir=" + dir, "models"})
}

type oauthToken struct {
	Access  string `json:"access_token"`
	Type    string `json:"token_type"`
	Refresh string `json:"refresh_token,omitempty"`
	Expiry  string `json:"expiry"`
}

type oauthFile struct {
	Token  *oauthToken `json:"token"`
	Method string      `json:"auth_method"`
	ID     string      `json:"id_token,omitempty"`
	Email  string      `json:"id_token_email,omitempty"` // in unifiedFile
}

// LoadSignIn reads the sign-in in the folder the operator ran the CLI with as
// --gemini_dir: the token file the CLI itself would read there, and the account's address and project from
// its logs and cache, which are only redacted. It refuses what it cannot
// vouch for, and its errors never quote a file's contents.
func LoadSignIn(dir string) (*SignIn, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return nil, fmt.Errorf("the sign-in folder: %w", err)
	}
	if abs == "/" {
		return nil, errors.New("the sign-in folder cannot be /: it is hidden from the sandbox")
	}
	name, err := signInFile(abs)
	if err != nil {
		return nil, fmt.Errorf("the sign-in folder: %w", err)
	}
	path := filepath.Join(abs, name)
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("no plan sign-in in %s (on a machine with a keyring the CLI may keep it there instead): %w", dir, err)
	}
	if !inside(abs, real) {
		return nil, fmt.Errorf("%s is a link out of the folder; name the folder that holds the file, so that it can be hidden from the sandbox", path)
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxToken {
		return nil, fmt.Errorf("%s is not a token file of at most %d bytes", path, maxToken)
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return nil, err
	}
	s, err := parseSignIn(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.Dir = abs
	// The agent can ask the plan for the account's address with the access
	// token, so a run has to know the address to keep it out of its files.
	addresses, known := loggedAddresses(abs)
	if !known {
		return nil, fmt.Errorf("the logs in %s name no signed-in account, so its address could not be kept out of the run's files: run `%s` once on this machine, which logs it", dir, modelsCommand(abs))
	}
	s.secrets = append(s.secrets, addresses...)
	if project := readInside(abs, "antigravity-cli/cache/default_project_id.txt", maxToken); project != nil {
		s.secrets = append(s.secrets, strings.TrimSpace(string(project)))
	}
	return s, nil
}

// parseSignIn builds the sandbox's copy from the fields named here only: a
// field this driver does not know might hold another secret, so it does not
// enter the sandbox. Neither does the refresh token or the ID token: a turn
// runs without both.
func parseSignIn(b []byte) (*SignIn, error) {
	var f oauthFile
	if json.Unmarshal(b, &f) != nil {
		return nil, errors.New("not a JSON object of the CLI's shape")
	}
	if f.Token == nil {
		return nil, errors.New("no token")
	}
	if f.Method != "consumer" {
		return nil, errors.New(`auth_method is not "consumer", the only plan sign-in the driver was checked on`)
	}
	t := *f.Token
	if err := redactable("access_token", t.Access); err != nil {
		return nil, err
	}
	for _, o := range []struct{ name, v string }{{"refresh_token", t.Refresh}, {"id_token", f.ID}} {
		if o.v == "" {
			continue
		}
		if err := redactable(o.name, o.v); err != nil {
			return nil, err
		}
	}
	if t.Type != "Bearer" {
		return nil, errors.New(`token_type is not "Bearer"`)
	}
	expires, err := time.Parse(time.RFC3339, t.Expiry)
	if err != nil {
		return nil, errors.New("expiry is not a time, so the run could not tell whether the token lasts")
	}
	out, err := json.Marshal(oauthFile{Token: &oauthToken{Access: t.Access, Type: t.Type, Expiry: t.Expiry}, Method: f.Method})
	if err != nil {
		return nil, err
	}
	secrets := claudecode.TokenSecrets(t.Access)
	if f.Email != "" {
		secrets = append(secrets, f.Email)
	}
	if t.Refresh != "" {
		secrets = append(secrets, claudecode.TokenSecrets(t.Refresh)...)
	}
	if f.ID != "" {
		secrets = append(secrets, claudecode.TokenSecrets(f.ID)...)
		// Google's ID token names the account in claims of its own.
		claims, _ := claudecode.JWTClaims(f.ID)
		for _, name := range []string{"sub", "name"} {
			if v, ok := claims[name].(string); ok {
				secrets = append(secrets, v)
			}
		}
	}
	var revocable []namedToken
	if t.Refresh != "" {
		revocable = append(revocable, namedToken{"refresh_token", t.Refresh})
	}
	revocable = append(revocable, namedToken{"access_token", t.Access})
	return &SignIn{Expires: expires, copy: out, secrets: secrets, revocable: revocable}, nil
}

// inside says whether path, with no symlinks left in it, is under dir.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// readInside is up to limit bytes of a regular file under dir, or nil when
// there is none there.
func readInside(dir, name string, limit int64) []byte {
	real, err := filepath.EvalSymlinks(filepath.Join(dir, name))
	if err != nil || !inside(dir, real) {
		return nil
	}
	if fi, err := os.Stat(real); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(real)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil
	}
	return b
}

// loggedAddresses is every e-mail address in the CLI's logs under dir, and
// whether one of them is on a line that names the signed-in account.
func loggedAddresses(dir string) (all []string, known bool) {
	const logs = "antigravity-cli/log"
	entries, err := os.ReadDir(filepath.Join(dir, logs))
	if err != nil {
		return nil, false
	}
	seen := map[string]bool{}
	for _, e := range entries {
		b := readInside(dir, filepath.Join(logs, e.Name()), maxLog)
		known = known || accountRE.Match(b)
		for _, a := range emailRE.FindAll(b, -1) {
			if s := string(a); !seen[s] {
				seen[s], all = true, append(all, s)
			}
		}
	}
	return all, known
}
