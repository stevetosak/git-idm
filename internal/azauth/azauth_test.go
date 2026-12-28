package azauth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIsHost(t *testing.T) {
	for host, want := range map[string]bool{
		"dev.azure.com": true, "DEV.azure.com": true, "contoso.visualstudio.com": true,
		"github.com": false, "": false, "evil-dev.azure.com": false, "dev.azure.com.evil.example": false,
		"visualstudio.com.evil.example": false, "evilvisualstudio.com": false,
	} {
		if got := IsHost(host); got != want {
			t.Errorf("IsHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestHTTPSRemote(t *testing.T) {
	for path, want := range map[string]string{
		"v3/contoso/My%20Project/repo": "https://dev.azure.com/contoso/My%20Project/_git/repo",
		"/v3/contoso/p/r":              "https://dev.azure.com/contoso/p/_git/r",
		"v3/contoso/p":                 "",
		"v3/contoso/p/r; rm -rf x":     "",
		"v3/contoso/p/r\x1b[31m":       "",
		"contoso/p/r":                  "",
	} {
		if got := HTTPSRemote(path); got != want {
			t.Errorf("HTTPSRemote(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestUserFromConfigDir(t *testing.T) {
	profile := `{"subscriptions": [
		{"id": "1", "isDefault": false, "user": {"name": "other@x.example", "type": "user"}},
		{"id": "2", "isDefault": true, "user": {"name": "w@x.example", "type": "user"}}]}`
	for name, tc := range map[string]struct{ content, want string }{
		"default subscription": {profile, "w@x.example"},
		"byte order mark":      {"\xef\xbb\xbf" + profile, "w@x.example"},
		"logged out":           {`{"installationId": "x"}`, ""},
		"no default":           {`{"subscriptions": [{"user": {"name": "w@x.example"}}]}`, ""},
		"broken":               {`{`, ""},
	} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "azureProfile.json"), []byte(tc.content), 0o600)
		if got := UserFromConfigDir(dir); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if got := UserFromConfigDir(t.TempDir()); got != "" {
		t.Errorf("no profile: %q", got)
	}
}

func fakeAz(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "az")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestToken(t *testing.T) {
	t.Setenv(ConfigEnv, "/inherited")
	az := fakeAz(t, `[ "$AZURE_CONFIG_DIR" = /identity/az ] || { echo "wrong folder $AZURE_CONFIG_DIR" >&2; exit 1; }
case "$*" in "account get-access-token --resource 499b84ac-1321-427f-aa17-267ca6975798 "*) echo tok.en;; *) exit 9;; esac
`)
	if got, err := Token(az, "/identity/az"); err != nil || got != "tok.en" {
		t.Fatalf("%q %v", got, err)
	}
	for name, tc := range map[string]struct{ body, want string }{
		"logged out": {"echo \"ERROR: Please run 'az login' to setup account.\" >&2\necho more >&2\nexit 1\n", "Please run 'az login' to setup account."},
		"silent":     {"exit 3\n", "exit status 3"},
		"empty":      {"exit 0\n", "unexpected answer"},
		"two lines":  {"echo a\necho b\n", "unexpected answer"},
	} {
		got, err := Token(fakeAz(t, tc.body), "/identity/az")
		if err == nil || got != "" || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "more") {
			t.Errorf("%s: %q %v, want %q", name, got, err, tc.want)
		}
	}
}

func TestTokenTimeout(t *testing.T) {
	old := Timeout
	t.Cleanup(func() { Timeout = old })
	Timeout = 100 * time.Millisecond
	if _, err := Token(fakeAz(t, "exec sleep 5\n"), "/identity/az"); err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Fatalf("want a timeout, got %v", err)
	}
}

func TestTokenErrorKinds(t *testing.T) {
	plain := errors.New("exit status 1")
	var dead *LoginError
	expired := tokenError("ERROR: AADSTS700082: The refresh token has expired.\nRun the command below to authenticate interactively:\naz login --tenant x\n", plain)
	if !errors.As(expired, &dead) || expired.Error() != "AADSTS700082: The refresh token has expired." {
		t.Errorf("expired = %v", expired)
	}
	offline := tokenError("ERROR: The command failed with an unexpected error. Here is the traceback:\nERROR: Failed to resolve host\nTraceback\n", plain)
	if errors.As(offline, &dead) || offline.Error() != "Failed to resolve host" {
		t.Errorf("offline = %v", offline)
	}
	if err := tokenError("\n", plain); err != plain {
		t.Errorf("empty = %v", err)
	}
}
