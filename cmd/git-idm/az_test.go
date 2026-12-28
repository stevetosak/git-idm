package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stevetosak/git-idm/internal/azauth"
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/gitgen"
	"github.com/stevetosak/git-idm/internal/shell"
)

func azSandbox(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_IDM_OVERRIDE", "")
	for _, key := range []string{azauth.ConfigEnv, azTokenEnv, azCheckEnv, shell.AzDirEnv} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	c := config.New()
	c.Identities["work"] = config.Identity{Name: "W", Email: "w@x.example", AzConfigDir: "~/az-work", AzUser: "w@x.example"}
	c.Identities["client"] = config.Identity{Name: "C", Email: "c@x.example", AzConfigDir: "~/az-client", AzUser: "c@x.example"}
	c.Identities["plain"] = config.Identity{Name: "P", Email: "p@x.example"}
	c.Rules = []config.Rule{{Path: "~/work/", Identity: "work"}, {Path: "~/client/", Identity: "client"}, {Path: "~/plain/", Identity: "plain"}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"work", "client", "plain", "other"} {
		os.MkdirAll(filepath.Join(home, d), 0o700)
	}
	azProfile(t, home, "az-work", "w@x.example")
	azProfile(t, home, "az-client", "c@x.example")
	return home
}

func azProfile(t *testing.T, home, dir, user string) {
	t.Helper()
	os.MkdirAll(filepath.Join(home, dir), 0o700)
	content := `{"subscriptions":[]}`
	if user != "" {
		content = `{"subscriptions":[{"isDefault":true,"user":{"name":"` + user + `"}}]}`
	}
	if err := os.WriteFile(filepath.Join(home, dir, "azureProfile.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAZFollowsFolderAndFailsClosed(t *testing.T) {
	set := func(key, value string) func(*testing.T, string) {
		return func(t *testing.T, home string) { t.Setenv(key, strings.ReplaceAll(value, "~", home)) }
	}
	cases := []struct {
		name, dir string
		setup     func(t *testing.T, home string)
		args      []string
		wantDir   string
		want      string
	}{
		{name: "follows the folder", dir: "work", args: []string{"repos", "pr", "list"}, wantDir: "~/az-work"},
		{name: "replaces the folder of another identity", dir: "work", setup: set(azauth.ConfigEnv, "~/az-client"), args: []string{"repos", "list"}, wantDir: "~/az-work"},
		{name: "own folder of the user", dir: "work", setup: set(azauth.ConfigEnv, "/my/az"), args: []string{"vm", "list"}, wantDir: "/my/az"},
		{name: "login keeps the folder that the user gives", dir: "work", setup: set(azauth.ConfigEnv, "~/az-client"), args: []string{"login"}, wantDir: "~/az-client"},
		{name: "login replaces what the hook set", dir: "work", setup: func(t *testing.T, home string) {
			t.Setenv(azauth.ConfigEnv, home+"/az-client")
			t.Setenv(shell.AzDirEnv, home+"/az-client")
		}, args: []string{"login"}, wantDir: "~/az-work"},
		{name: "wrong account", dir: "work", setup: func(t *testing.T, home string) { azProfile(t, home, "az-work", "martin@x.example") }, args: []string{"repos", "pr", "create"},
			want: "az is logged in as martin@x.example, but work uses w@x.example, so az stops here\n  fix:       AZURE_CONFIG_DIR=~/az-work az login"},
		{name: "logged out", dir: "work", setup: func(t *testing.T, home string) { azProfile(t, home, "az-work", "") }, args: []string{"repos", "list"}, want: "az is not logged in for work (~/az-work)"},
		{name: "identity without az", dir: "plain", args: []string{"repos", "list"}, want: "plain has no az login, so az stops here\n  fix:       git-idm edit plain --az-user"},
		{name: "unbound folder", dir: "other", args: []string{"repos", "list"}, want: "no identity is bound to this folder, so az stops here"},
		{name: "token in env", dir: "work", setup: set(azTokenEnv, "secret"), args: []string{"repos", "list"}, want: "AZURE_DEVOPS_EXT_PAT is set: az would use that token"},
		{name: "skip once", dir: "plain", setup: set(azCheckEnv, "0"), args: []string{"vm", "list"}, wantDir: ""},
		{name: "version is never checked", dir: "plain", args: []string{"--version"}, wantDir: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := azSandbox(t)
			if tc.setup != nil {
				tc.setup(t, home)
			}
			t.Chdir(filepath.Join(home, tc.dir))
			real := filepath.Join(home, "tools", "az")
			executable(t, real)
			t.Setenv("PATH", filepath.Dir(real))
			ran, dir := false, ""
			old := execTool
			t.Cleanup(func() { execTool = old })
			execTool = func(path string, argv, env []string) error {
				if path != real || strings.Join(argv, " ") != "az "+strings.Join(tc.args, " ") {
					t.Errorf("exec %s %q", path, argv)
				}
				ran, dir = true, envValue(env, azauth.ConfigEnv)
				return nil
			}
			root := newRootCmd()
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(append([]string{"az"}, tc.args...))
			err := root.Execute()
			if tc.want != "" {
				if err == nil || ran || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "skip once: GIT_IDM_AZ_CHECK=0 az "+tc.args[0]) || strings.Contains(err.Error(), "secret") {
					t.Fatalf("want refusal %q: ran=%v err=%v", tc.want, ran, err)
				}
				return
			}
			if err != nil || !ran || dir != strings.ReplaceAll(tc.wantDir, "~", home) {
				t.Fatalf("ran=%v err=%v %s=%q, want %q", ran, err, azauth.ConfigEnv, dir, tc.wantDir)
			}
		})
	}
}

func TestAzureCredentialSkipsTheShim(t *testing.T) {
	home := azSandbox(t)
	shim, real := filepath.Join(home, "shim", "az"), filepath.Join(home, "tools", "az")
	executable(t, real)
	executable(t, shim)
	os.WriteFile(shim, []byte(gitgen.RenderShim("/bin/git-idm", gitgen.AZ)), 0o755)
	t.Setenv("PATH", filepath.Dir(shim)+":"+filepath.Dir(real))
	old := azureToken
	t.Cleanup(func() { azureToken = old })
	azureToken = func(az, dir string) (string, error) {
		if az != real {
			t.Errorf("az = %s, want %s", az, real)
		}
		return "tok", nil
	}
	var out, errOut bytes.Buffer
	if err := runCredential(strings.NewReader("protocol=https\nhost=dev.azure.com\n\n"), &out, &errOut, "work", "get"); err != nil || !strings.Contains(out.String(), "password=tok\n") {
		t.Fatalf("%v %q %q", err, out.String(), errOut.String())
	}
}
