package doctor

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stevetosak/git-idm/internal/azauth"
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/resolve"
)

func azureProfile(t *testing.T, home, dir, user string) {
	t.Helper()
	os.MkdirAll(filepath.Join(home, dir), 0o700)
	profile := `{"subscriptions":[{"isDefault":true,"user":{"name":"` + user + `"}}]}`
	if err := os.WriteFile(filepath.Join(home, dir, "azureProfile.json"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorChecksAzureLogins(t *testing.T) {
	home, c, a := setup(t)
	for _, name := range []string{"good", "dead", "offline", "other", "missing"} {
		azureProfile(t, home, "az-"+name, name+"@corp.example")
		c.Identities[name] = config.Identity{Name: name, Email: name + "@x.example", AzUser: name + "@corp.example", AzConfigDir: "~/az-" + name}
	}
	c.Identities["good2"] = config.Identity{Name: "g", Email: "g2@x.example", AzUser: "GOOD@corp.example", AzConfigDir: "~/az-good"}
	c.Identities["other"] = config.Identity{Name: "o", Email: "o@x.example", AzUser: "expected@corp.example", AzConfigDir: "~/az-other"}
	c.Identities["out"] = config.Identity{Name: "u", Email: "u@x.example", AzUser: "u@corp.example", AzConfigDir: "~/az-out"}
	c.Identities["nofolder"] = config.Identity{Name: "f", Email: "f@x.example", AzUser: "f@corp.example"}
	c.Identities["nouser"] = config.Identity{Name: "n", Email: "n@x.example", AzConfigDir: "~/az-good"}

	var mu sync.Mutex
	calls := map[string]int{}
	env := Env{Getenv: func(string) string { return "" }, AzureToken: func(dir string) error {
		mu.Lock()
		calls[filepath.Base(dir)]++
		mu.Unlock()
		switch filepath.Base(dir) {
		case "az-dead":
			return &azauth.LoginError{Reason: "AADSTS700082: expired"}
		case "az-offline":
			return errors.New("Failed to resolve host")
		case "az-missing":
			return azauth.ErrNotInstalled
		}
		return nil
	}}
	checks := Run(c, a, resolve.Result{}, env)
	for text, want := range map[string]Check{
		"good: az logged in as good@corp.example, az gives a token":                         {Level: OK},
		"good2: az logged in as good@corp.example, az gives a token":                        {Level: OK},
		"dead: the az login of dead@corp.example does not work any more: AADSTS700082":      {Level: Fail, Fix: "git-idm login dead --azure"},
		"offline: az logged in as offline@corp.example, but the token could not be checked": {Level: Warn},
		"other: az is logged in as other@corp.example, config expects expected@corp":        {Level: Fail, Fix: "git-idm login other --azure"},
		"out: az is not logged in (~/az-out)":                                               {Level: Fail, Fix: "git-idm login out --azure"},
		"nofolder: the Azure account f@corp.example has no az login folder":                 {Level: Fail, Fix: "git-idm login nofolder --azure"},
		"nouser: az is logged in as good@corp.example, but the config has no Azure":         {Level: Fail, Fix: "git-idm login nouser --azure"},
		"missing: az is not installed":                                                      {Level: Fail, Fix: "install the Azure CLI"},
	} {
		ch := find(checks, text)
		if ch == nil || ch.Level != want.Level || ch.Fix != want.Fix {
			t.Errorf("%q: got %+v", text, ch)
		}
	}
	if calls["az-good"] != 1 || calls["az-out"] != 0 {
		t.Errorf("calls = %v", calls)
	}
	if ch := find(checks, "default az folder"); ch != nil {
		t.Errorf("~/.azure has no login: %+v", ch)
	}
	azureProfile(t, home, ".azure", "me@corp.example")
	if ch := find(Run(c, a, resolve.Result{}, env), "the default az folder ~/.azure is logged in as me@corp.example"); ch == nil || ch.Level != Info {
		t.Errorf("default folder: %+v", ch)
	}
}

func TestDoctorSaysNothingAboutAzureWithoutAnAccount(t *testing.T) {
	home, c, a := setup(t)
	azureProfile(t, home, ".azure", "me@corp.example")
	if ch := find(run(c, a, nil), "azure"); ch != nil {
		t.Errorf("got %+v", ch)
	}
}
