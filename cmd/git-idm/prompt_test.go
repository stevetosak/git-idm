package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stevetosak/git-idm/internal/config"
)

func runPrompt(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append([]string{"prompt"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestPromptHideAndShow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_IDM_NO_UPDATE_CHECK", "1")
	t.Chdir(home)
	if err := uiConfig().Save(); err != nil {
		t.Fatal(err)
	}
	stamp, err := config.DefaultStampPath()
	if err != nil {
		t.Fatal(err)
	}

	shown, err := runPrompt(t)
	if err != nil || strings.TrimSpace(shown) == "" {
		t.Fatalf("prompt before hide = %q, %v", shown, err)
	}

	if err := os.Remove(stamp); err != nil {
		t.Fatal(err)
	}
	if msg, err := runPrompt(t, "hide"); err != nil || !strings.Contains(msg, "git-idm prompt show") {
		t.Fatalf("prompt hide = %q, %v", msg, err)
	}
	if c, err := config.Load(); err != nil || !c.HidePrompt {
		t.Fatalf("config after hide: hide_prompt=%v, %v", c != nil && c.HidePrompt, err)
	}
	if _, err := os.Stat(stamp); err != nil {
		t.Fatalf("hide must touch the stamp so open shells resync: %v", err)
	}
	if got, err := runPrompt(t); err != nil || got != "" {
		t.Fatalf("prompt while hidden = %q, %v", got, err)
	}

	if _, err := runPrompt(t, "show"); err != nil {
		t.Fatal(err)
	}
	if got, err := runPrompt(t); err != nil || got != shown {
		t.Fatalf("prompt after show = %q, want %q (%v)", got, shown, err)
	}
}

func TestPromptRejectsUnknownMode(t *testing.T) {
	if _, err := runPrompt(t, "off"); err == nil || !strings.Contains(err.Error(), `invalid argument "off"`) {
		t.Fatalf("prompt off: %v", err)
	}
	if _, err := runPrompt(t, "hide", "show"); err == nil {
		t.Fatal("prompt with two modes must fail")
	}
}
