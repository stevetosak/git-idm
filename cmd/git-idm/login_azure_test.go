package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/setup"
)

func TestEditMenuKeepsTheAzureAccount(t *testing.T) {
	env := newLoginEnv(t, true)
	c := loadConfig(t)
	c.Identities["solo"] = config.Identity{Name: "J", Email: "j@solo.example", AzUser: "j@solo.example", AzConfigDir: "~/az"}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	env.answers.lines = []string{"1", "Jane", "8"}
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"edit", "solo"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "updated solo: author name") {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if id := loadConfig(t).Identities["solo"]; id.Name != "Jane" || id.AzUser != "j@solo.example" || id.AzConfigDir != "~/az" {
		t.Fatalf("identity = %+v", id)
	}
}

const loginFakeAZ = `#!/bin/sh
case "$1 $2" in
  "login --allow-no-subscriptions")
    echo "login" >> "$HOME/azcalls"
    printf '{"subscriptions":[{"isDefault":true,"user":{"name":"%s"}}]}' "$AZ_LOGIN_AS" > "$AZURE_CONFIG_DIR/azureProfile.json" ;;
  "account get-access-token") echo token ;;
esac
`

func newAzureLoginEnv(t *testing.T, terminal bool) *loginEnv {
	t.Helper()
	env := newLoginEnv(t, terminal)
	az := filepath.Join(env.home, "fakebin", "az")
	if err := os.WriteFile(az, []byte(loginFakeAZ), 0o755); err != nil {
		t.Fatal(err)
	}
	base := newExecutor
	newExecutor = func(cmd *cobra.Command) (*setup.Executor, error) {
		ex, err := base(cmd)
		ex.Tools.AZ = az
		return ex, err
	}
	return env
}

func runRoot(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestAzureLoginFromFirstLoginToRemove(t *testing.T) {
	env := newAzureLoginEnv(t, true)
	t.Setenv("AZ_LOGIN_AS", "j@corp.example")
	env.answers.lines = []string{"1"}
	out, err := runRoot(t, "login", "solo", "--azure")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"✓ solo uses the Azure account j@corp.example (~/.config/git-idm/az/solo)", "only solo has an Azure account"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	id := loadConfig(t).Identities["solo"]
	if id.AzUser != "j@corp.example" || id.AzConfigDir != "~/.config/git-idm/az/solo" || id.GHUser != "" {
		t.Fatalf("identity = %+v", id)
	}
	gitconfig, _ := os.ReadFile(filepath.Join(env.home, ".config", "git-idm", "generated", "solo.gitconfig"))
	if !strings.Contains(string(gitconfig), "dev.azure.com") {
		t.Fatalf("git config not applied:\n%s", gitconfig)
	}

	t.Setenv("AZ_LOGIN_AS", "other@corp.example")
	env.answers.lines = []string{"n"}
	if out, err = runRoot(t, "login", "solo"); err != nil || !strings.Contains(out, "the login of other@corp.example was not kept, solo still uses j@corp.example") {
		t.Fatalf("%v\n%s", err, out)
	}
	env.answers.lines = []string{"y"}
	if out, err = runRoot(t, "login", "solo"); err != nil || loadConfig(t).Identities["solo"].AzUser != "other@corp.example" {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = runRoot(t, "ls"); err != nil || !strings.Contains(out, "AZURE") || !strings.Contains(out, "other@corp.example") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = runRoot(t, "rm", "solo", "--yes"); err != nil || !strings.Contains(out, "deleted the Azure login (other@corp.example)") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(env.home, ".config", "git-idm", "az", "solo")); !os.IsNotExist(err) {
		t.Fatalf("the login folder is still there: %v", err)
	}
}

func TestLoginKeepsGitHubAsTheDefault(t *testing.T) {
	env := newAzureLoginEnv(t, false)
	t.Setenv("LOGIN_AS", "jane")
	if out, err := runRoot(t, "login", "personal"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(env.home, "azcalls")); !os.IsNotExist(err) {
		t.Fatal("login without --azure must use GitHub")
	}
	if _, err := runRoot(t, "login", "personal", "--azure"); err == nil || !strings.Contains(err.Error(), "run it in a terminal") {
		t.Fatalf("err = %v", err)
	}
}

func TestAddWithAzureFlags(t *testing.T) {
	newAzureLoginEnv(t, false)
	out, err := runRoot(t, "add", "corp", "--name", "J", "--email", "j@corp.example", "--az-user", "j@corp.example", "--az-config-dir", "~/az")
	if id := loadConfig(t).Identities["corp"]; err != nil || id.AzUser != "j@corp.example" || id.AzConfigDir != "~/az" {
		t.Fatalf("%+v %v\n%s", id, err, out)
	}
}
