package shell

import (
	"testing"

	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/resolve"
)

func TestSegment(t *testing.T) {
	c := config.New()
	c.Identities["work"] = config.Identity{Name: "W", Email: "w@x.example", Color: "green"}
	c.Identities["client"] = config.Identity{Name: "C", Email: "c@x.example", Color: "magenta"}
	normal := config.Rule{Path: "~/Work/", Identity: "work"}
	temp := config.Rule{Path: "~/Work/", Identity: "client", Temporary: true, Was: "work"}
	cases := []struct {
		res  resolve.Result
		want string
	}{
		{resolve.Result{Identity: "work", Source: resolve.SourceRule, Rule: &normal}, "%F{green}work%f"},
		{resolve.Result{Identity: "client", Source: resolve.SourceRule, Rule: &temp}, "%B%F{yellow}client (temp)%f%b"},
		{resolve.Result{Identity: "work", Source: resolve.SourceOverride, Rule: &temp}, "%B%F{red}work (override)%f%b"},
		{resolve.Result{Identity: "client", Source: resolve.SourceRule, Rule: &temp, LocalEmail: "o@x.example"}, "%B%F{yellow}client (temp) (repo user)%f%b"},
		{resolve.Result{}, ""},
		{resolve.Result{Source: resolve.SourceNone, Suggested: "work"}, "%B%F{red}no identity%f%b"},
	}
	for _, tc := range cases {
		if got := Segment(Zsh, c, tc.res); got != tc.want {
			t.Errorf("Segment(%+v) = %q, want %q", tc.res, got, tc.want)
		}
	}
	c.HidePrompt = true
	for _, tc := range cases {
		for _, sh := range Supported {
			if got := Segment(sh, c, tc.res); got != "" {
				t.Errorf("hidden Segment(%s, %+v) = %q, want empty", sh, tc.res, got)
			}
		}
	}
}

func TestHiddenPromptKeepsGHAndExportsEmptySegment(t *testing.T) {
	c := config.New()
	c.HidePrompt = true
	c.Identities["work"] = config.Identity{Name: "W", Email: "w@x.example", GHConfigDir: "/h/gh-work"}
	res := resolve.Result{Identity: "work", Source: resolve.SourceRule}
	want := "export GH_CONFIG_DIR='/h/gh-work'\nexport _GIT_IDM_GH_DIR='/h/gh-work'\nexport _GIT_IDM_SEGMENT=''\n"
	if got := Sync(Bash, c, res); got != want {
		t.Errorf("Sync:\n got  %q\n want %q", got, want)
	}
}

func TestFishOutput(t *testing.T) {
	t.Setenv(resolve.OverrideEnv, "")
	c := config.New()
	c.Identities["it's"] = config.Identity{Name: "W", Email: "w@x.example", GHConfigDir: `/h/gh \ it's`}
	res := resolve.Result{Identity: "it's", Source: resolve.SourceRule}
	want := "set -gx GH_CONFIG_DIR '/h/gh \\\\ it\\'s'\nset -gx _GIT_IDM_GH_DIR '/h/gh \\\\ it\\'s'\nset -gx _GIT_IDM_SEGMENT '\x1b[36mit\\'s\x1b[0m'\n"
	if got := Sync(Fish, c, res); got != want {
		t.Errorf("Sync:\n got  %q\n want %q", got, want)
	}
	if got := Sync(Fish, c, resolve.Result{}); got != "set -e GH_CONFIG_DIR _GIT_IDM_GH_DIR\nset -gx _GIT_IDM_SEGMENT ''\n" {
		t.Errorf("Sync without identity: %q", got)
	}
}

func TestSyncAzure(t *testing.T) {
	t.Setenv(AzDirEnv, "")
	c := config.New()
	c.HidePrompt = true
	c.Identities["work"] = config.Identity{Name: "W", Email: "w@x.example", AzConfigDir: "/h/az"}
	c.Identities["plain"] = config.Identity{Name: "P", Email: "p@x.example"}
	at := func(name string) string {
		return Sync(Bash, c, resolve.Result{Identity: name, Source: resolve.SourceRule})
	}
	head, tail := "unset GH_CONFIG_DIR _GIT_IDM_GH_DIR\n", "export _GIT_IDM_SEGMENT=''\n"
	leave := "unset AZURE_CONFIG_DIR _GIT_IDM_AZ_DIR\n"
	if got, want := at("work"), head+"export AZURE_CONFIG_DIR='/h/az'\nexport _GIT_IDM_AZ_DIR='/h/az'\n"+tail; got != want {
		t.Errorf("work:\n got  %q\n want %q", got, want)
	}
	if got, want := at("plain"), head+leave+tail; got != want {
		t.Errorf("plain:\n got  %q\n want %q", got, want)
	}
	delete(c.Identities, "work")
	if got, want := at("plain"), head+tail; got != want {
		t.Errorf("no Azure: the user's own AZURE_CONFIG_DIR must stay:\n got  %q\n want %q", got, want)
	}
	t.Setenv(AzDirEnv, "/h/az")
	if got, want := at("plain"), head+leave+tail; got != want {
		t.Errorf("Azure was removed: an open shell must be cleaned:\n got  %q\n want %q", got, want)
	}
}
