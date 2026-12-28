package setup

import (
	"strings"
	"testing"

	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/importer"
)

func reviewAzure(t *testing.T, answer string) (*config.Config, *fakePrompter) {
	t.Helper()
	found := foundConfig()
	work := found.Identities["work"]
	work.AzUser, work.AzConfigDir = "jane@work.example", "~/.azure"
	found.Identities["work"] = work
	f := &fakePrompter{t: t, answers: map[string][]string{
		"Identity personal":               {"keep"},
		"Identity projects":               {"skip"},
		"Identity work":                   {"rename"},
		"New name for work":               {"acme"},
		"Default identity":                {"<default>"},
		"Azure account jane@work.example": {answer},
		"Save this config and apply it?":  {"<default>"},
	}}
	c, err := (&Reviewer{Prompt: f, Azure: importer.AzureLogin{User: "jane@work.example", Dir: "~/.azure", Identity: "work"}}).Run(found)
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func TestReviewAzureLogin(t *testing.T) {
	c, f := reviewAzure(t, "<default>")
	if c.Identities["acme"].AzUser != "jane@work.example" || !strings.Contains(f.notes["Summary"], "az       jane@work.example (~/.azure)") {
		t.Fatalf("the match must follow the rename: %+v\n%s", c.Identities["acme"], f.notes["Summary"])
	}
	c, _ = reviewAzure(t, "personal")
	if c.Identities["acme"].AzConfigDir != "" || c.Identities["personal"].AzConfigDir != "~/.azure" {
		t.Fatalf("identities = %+v", c.Identities)
	}
	c, _ = reviewAzure(t, "none")
	if c.Identities["acme"].AzUser != "" || c.Identities["acme"].AzConfigDir != "" {
		t.Fatalf("identities = %+v", c.Identities)
	}
}
