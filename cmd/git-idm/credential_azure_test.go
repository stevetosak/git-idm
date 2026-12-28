package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stevetosak/git-idm/internal/config"
)

func TestAzureCredentialGivesOnlyTheIdentityAccount(t *testing.T) {
	azure := "protocol=https\nhost=dev.azure.com\nusername=contoso\n\n"
	cases := []struct {
		name, input, identity, action, user string
		azErr                               error
		noAz                                bool
		want, stderr                        string
	}{
		{name: "right account", identity: "work", user: "W@x.example",
			want: "protocol=https\nhost=dev.azure.com\nusername=W@x.example\npassword=tok\n"},
		{name: "old host", identity: "work", user: "w@x.example", input: "protocol=https\nhost=contoso.visualstudio.com\n\n",
			want: "protocol=https\nhost=contoso.visualstudio.com\nusername=w@x.example\npassword=tok\n"},
		{name: "other account", identity: "work", user: "martin@x.example", want: "quit=1\n",
			stderr: "az is logged in as martin@x.example, but work uses w@x.example, so git stops here\n  fix: AZURE_CONFIG_DIR=~/az-work az login"},
		{name: "logged out", identity: "work", want: "quit=1\n", stderr: "az is not logged in for work (~/az-work)"},
		{name: "az fails", identity: "work", user: "w@x.example", azErr: errors.New("AADSTS700082 expired"), want: "quit=1\n",
			stderr: "az has no token for work (AADSTS700082 expired)"},
		{name: "az missing", identity: "work", user: "w@x.example", noAz: true, want: "quit=1\n", stderr: "az is not installed"},
		{name: "no az login", identity: "plain", want: "quit=1\n", stderr: "plain has no az login"},
		{name: "no az_user", identity: "nouser", want: "quit=1\n", stderr: "nouser has no az_user"},
		{name: "unbound folder", identity: "", want: "quit=1\n", stderr: "no identity is bound to this folder"},
		{name: "plain http", identity: "work", user: "w@x.example", input: "protocol=http\nhost=dev.azure.com\n\n"},
		{name: "store", identity: "work", action: "store"},
		{name: "erase", identity: "work", action: "erase", stderr: "Azure DevOps refused the token of work (w@x.example)"},
		{name: "erase without az", identity: "plain", action: "erase"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			c := config.New()
			c.Identities["work"] = config.Identity{Name: "W", Email: "w@x.example", AzUser: "w@x.example", AzConfigDir: "~/az-work"}
			c.Identities["plain"] = config.Identity{Name: "P", Email: "p@x.example"}
			c.Identities["nouser"] = config.Identity{Name: "N", Email: "n@x.example", AzConfigDir: "~/az-n"}
			if err := c.Save(); err != nil {
				t.Fatal(err)
			}
			tools := filepath.Join(home, "tools")
			os.MkdirAll(tools, 0o700)
			if !tc.noAz {
				executable(t, filepath.Join(tools, "az"))
			}
			t.Setenv("PATH", tools)
			if tc.user != "" {
				os.MkdirAll(filepath.Join(home, "az-work"), 0o700)
				os.WriteFile(filepath.Join(home, "az-work", "azureProfile.json"),
					[]byte(`{"subscriptions":[{"isDefault":true,"user":{"name":"`+tc.user+`"}}]}`), 0o600)
			}
			old := azureToken
			t.Cleanup(func() { azureToken = old })
			azureToken = func(az, dir string) (string, error) {
				if az != filepath.Join(tools, "az") || dir != "~/az-work" {
					t.Errorf("az %s dir %s", az, dir)
				}
				if tc.azErr != nil {
					return "", tc.azErr
				}
				return "tok", nil
			}
			input, action := tc.input, tc.action
			if input == "" {
				input = azure
			}
			if action == "" {
				action = "get"
			}
			var out, errOut bytes.Buffer
			if err := runCredential(strings.NewReader(input), &out, &errOut, tc.identity, action); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.want {
				t.Errorf("stdout = %q, want %q", out.String(), tc.want)
			}
			if !strings.Contains(errOut.String(), tc.stderr) || (tc.stderr == "" && errOut.Len() > 0) {
				t.Errorf("stderr = %q, want %q", errOut.String(), tc.stderr)
			}
		})
	}
}
