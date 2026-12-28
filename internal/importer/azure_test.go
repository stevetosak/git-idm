package importer

import (
	"path/filepath"
	"testing"

	"github.com/stevetosak/git-idm/internal/config"
)

func TestImportAzureLogin(t *testing.T) {
	profile := func(user string) string {
		return `{"subscriptions":[{"isDefault":true,"user":{"name":"` + user + `"}}]}`
	}
	home := sandboxHome(t)
	write(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = J\n\temail = jane@work.example\n[includeIf \"gitdir:~/C/\"]\n\tpath = ~/.gitconfig-client\n")
	write(t, filepath.Join(home, ".gitconfig-client"), "[user]\n\temail = jane@client.example\n")
	write(t, filepath.Join(home, ".azure", "azureProfile.json"), profile("Jane@Work.example"))
	write(t, filepath.Join(home, "C", ".envrc"), "export AZURE_CONFIG_DIR=\"$HOME/.azure-c\"\n")
	write(t, filepath.Join(home, ".azure-c", "azureProfile.json"), profile("jane@tenant.example"))

	res, err := Import(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if id := res.Config.Identities["work"]; id.AzUser != "Jane@Work.example" || id.AzConfigDir != "~/.azure" {
		t.Errorf("work = %+v", id)
	}
	if id := res.Config.Identities["client"]; id.AzUser != "jane@tenant.example" || id.AzConfigDir != "~/.azure-c" {
		t.Errorf("client = %+v", id)
	}
	if res.Azure != (AzureLogin{User: "Jane@Work.example", Dir: "~/.azure", Identity: "work"}) {
		t.Errorf("azure = %+v", res.Azure)
	}
	if got := EnvrcLegacy([]config.Rule{{Path: "~/C/", Identity: "client"}}); len(got) != 0 {
		t.Errorf("an .envrc with only AZURE_CONFIG_DIR must stay: %+v", got)
	}

	write(t, filepath.Join(home, ".azure", "azureProfile.json"), profile("someone@else.example"))
	if res, err = Import(Options{}); err != nil {
		t.Fatal(err)
	}
	if res.Azure.Identity != "" || res.Config.Identities["work"].AzConfigDir != "" {
		t.Errorf("an account with another email must not be guessed: %+v %+v", res.Azure, res.Config.Identities["work"])
	}
}
