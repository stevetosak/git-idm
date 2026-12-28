package setup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stevetosak/git-idm/internal/config"
)

const fakeAZ = `#!/bin/sh
case "$1 $2" in
  "login --allow-no-subscriptions")
    [ -n "$AZ_LOGIN_FAIL" ] && { echo "cancelled" >&2; exit 1; }
    printf '{"subscriptions":[{"id":"s","isDefault":true,"user":{"name":"%s"}}]}' "$AZ_LOGIN_AS" > "$AZURE_CONFIG_DIR/azureProfile.json"
    echo "cache-of-$AZ_LOGIN_AS" > "$AZURE_CONFIG_DIR/msal_token_cache.json" ;;
  "account get-access-token")
    [ -n "$AZ_NO_TOKEN" ] && { echo "AADSTS50076" >&2; exit 1; }
    cat "$AZURE_CONFIG_DIR/msal_token_cache.json" ;;
esac
`

func azureFixture(t *testing.T) (string, *Executor, *bytes.Buffer) {
	t.Helper()
	home := sandbox(t)
	az := filepath.Join(home, "az")
	os.WriteFile(az, []byte(fakeAZ), 0o755)
	for _, k := range []string{"AZ_LOGIN_FAIL", "AZ_NO_TOKEN"} {
		t.Setenv(k, "")
	}
	t.Setenv("AZ_LOGIN_AS", "jane@corp.example")
	var out bytes.Buffer
	return home, &Executor{Tools: Tools{AZ: az}, ConfigDir: filepath.Join(home, ".config", "git-idm"), Out: &out}, &out
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAzureLogin(t *testing.T) {
	_, ex, out := azureFixture(t)
	user, dir, err := ex.AzureLogin("work")
	if err != nil || user != "jane@corp.example" || dir != "~/.config/git-idm/az/work" {
		t.Fatalf("%q %q %v\n%s", user, dir, err, out)
	}
	if left, _ := filepath.Glob(filepath.Join(ex.AzureLoginDir("work"), ".git-idm-login-*")); len(left) != 0 {
		t.Fatalf("scratch folder left: %v", left)
	}
	info, err := os.Stat(filepath.Join(ex.AzureLoginDir("work"), "msal_token_cache.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token cache: %v %v", info, err)
	}
	if _, _, err := ex.AzureLogin("work"); err == nil {
		t.Fatal("an existing login must not be replaced")
	}
}

func TestAzureLoginFailureLeavesNoFolder(t *testing.T) {
	for _, k := range []string{"AZ_LOGIN_FAIL", "AZ_NO_TOKEN"} {
		_, ex, _ := azureFixture(t)
		t.Setenv(k, "1")
		if _, _, err := ex.AzureLogin("work"); err == nil {
			t.Fatalf("%s: want an error", k)
		}
		if fileExists(ex.AzureLoginDir("work")) {
			t.Fatalf("%s: the folder is still there", k)
		}
	}
}

func TestAzureReloginReplacesOnlyAnAcceptedLogin(t *testing.T) {
	_, ex, _ := azureFixture(t)
	_, dir, err := ex.AzureLogin("work")
	if err != nil {
		t.Fatal(err)
	}
	folder := ex.AzureLoginDir("work")
	extension := filepath.Join(folder, "cliextensions", "azure-devops")
	os.MkdirAll(extension, 0o700)
	t.Setenv("AZ_LOGIN_AS", "other@corp.example")

	reject := func(string) (bool, error) { return false, nil }
	if user, used, err := ex.AzureRelogin(dir, reject); err != nil || used || user != "other@corp.example" {
		t.Fatalf("%q %v %v", user, used, err)
	}
	t.Setenv("AZ_NO_TOKEN", "1")
	if _, used, err := ex.AzureRelogin(dir, nil); err == nil || used {
		t.Fatalf("a login without a token must fail: %v %v", used, err)
	}
	t.Setenv("AZ_NO_TOKEN", "")
	if got := readFile(t, filepath.Join(folder, "msal_token_cache.json")); got != "cache-of-jane@corp.example\n" {
		t.Fatalf("the old login changed: %q", got)
	}

	accept := func(string) (bool, error) { return true, nil }
	if _, used, err := ex.AzureRelogin(dir, accept); err != nil || !used {
		t.Fatalf("%v %v", used, err)
	}
	if user, err := ex.AzureAccount(dir); err != nil || user != "other@corp.example" {
		t.Fatalf("%q %v", user, err)
	}
	if !fileExists(extension) {
		t.Fatal("the az extensions must stay")
	}
}

func TestDeleteAzureLoginKeepsForeignFolders(t *testing.T) {
	home, ex, _ := azureFixture(t)
	foreign := filepath.Join(home, ".azure")
	nested := filepath.Join(ex.AzureRoot(), "a", "b")
	for _, dir := range []string{foreign, nested} {
		os.MkdirAll(dir, 0o700)
	}
	for _, dir := range []string{"", "~/.azure", ex.AzureRoot(), nested, ex.AzureRoot() + "/../../../.azure"} {
		ex.DeleteAzureLogin(dir)
	}
	if !fileExists(foreign) || !fileExists(nested) {
		t.Fatal("a folder that git-idm does not manage was deleted")
	}
	ex.DeleteAzureLogin("~/.config/git-idm/az/a")
	if fileExists(filepath.Join(ex.AzureRoot(), "a")) {
		t.Fatal("the managed folder is still there")
	}
}

func TestWizardAzure(t *testing.T) {
	var loggedOut []string
	access := &AzureAccess{
		Login:  func(name string) (string, string, error) { return "jane@corp.example", "~/az/" + name, nil },
		Logout: func(dir string) { loggedOut = append(loggedOut, dir) },
		Verify: func(dir string) (string, error) {
			if dir == "~/broken" {
				return "", errors.New("expired")
			}
			return "old@corp.example", nil
		},
		Logins: []SavedLogin{{User: "x", Dir: "~/broken"}, {User: "old@corp.example", Dir: "~/old"}},
	}
	f := &fakePrompter{t: t, answers: map[string][]string{"Azure account": {"use:~/broken", "use:~/old"}}}
	p, err := (&Wizard{Prompt: f, Azure: access}).AskAzure("work")
	if err != nil || p.AzUser != "old@corp.example" || p.AzConfigDir != "~/old" || p.NewAzLogin {
		t.Fatalf("%+v %v", p, err)
	}

	f = &fakePrompter{t: t, answers: map[string][]string{
		"Edit personal": {"azure", "azure", "azure", "cancel"},
		"Azure account": {"login", "remove", "login"},
	}}
	if _, err := (&Editor{Prompt: f, Config: editConfig(), Azure: access}).Run("personal"); !errors.Is(err, ErrAborted) {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(loggedOut, ","); got != "~/az/personal,~/az/personal" {
		t.Fatalf("a login that is not saved must be deleted: %s", got)
	}
}

func TestRemoveAzureLogin(t *testing.T) {
	_, ex, _ := azureFixture(t)
	if _, _, err := ex.AzureLogin("a"); err != nil {
		t.Fatal(err)
	}
	c := config.New()
	c.Identities["a"] = config.Identity{Name: "A", Email: "a@x.example", AzUser: "jane@corp.example", AzConfigDir: "~/.config/git-idm/az/a"}
	c.Identities["foreign"] = config.Identity{Name: "F", Email: "f@x.example", AzUser: "f@x.example", AzConfigDir: "~/.azure"}
	r := &Remover{Config: c, ManagedAzRoot: ex.AzureRoot()}
	if p, _ := r.Recommended("foreign"); p.DeleteAzure || !strings.Contains(strings.Join(p.Kept, "\n"), "Azure login in ~/.azure") {
		t.Fatalf("plan = %+v", p)
	}
	c.Identities["b"] = c.Identities["a"]
	if p, _ := r.Recommended("a"); p.DeleteAzure {
		t.Fatal("b uses the same login")
	}
	delete(c.Identities, "b")
	f := &fakePrompter{t: t, answers: map[string][]string{
		"Delete the Azure login (jane@corp.example)?": {"<default>"},
		"Remove a?": {"yes"},
	}}
	r.Prompt = f
	p, err := r.Ask("a")
	if err != nil || !p.DeleteAzure || !strings.Contains(p.Summary(c), "delete the Azure login (jane@corp.example)") {
		t.Fatalf("%+v %v", p, err)
	}
	if failed := ex.Remove(c, p); len(failed) != 0 || fileExists(ex.AzureLoginDir("a")) {
		t.Fatalf("failed = %v", failed)
	}
}
