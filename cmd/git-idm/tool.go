package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/gitgen"
	"github.com/stevetosak/git-idm/internal/resolve"
)

type folderTool struct {
	gitgen.Tool
	configEnv    string
	markerEnv    string
	checkEnv     string
	userField    string
	tokenEnvs    []string
	unchecked    map[string]bool
	keepsOwnDir  map[string]bool
	configDir    func(config.Identity) string
	expectedUser func(config.Identity) string
	loggedInAs   func(dir string) string
	loginFix     func(name string, id config.Identity) string
}

type toolTarget struct {
	res      resolve.Result
	name     string
	identity config.Identity
	managed  bool
	err      error
}

var execTool = syscall.Exec

func newToolCmd(t folderTool) *cobra.Command {
	return &cobra.Command{
		Use:                t.Name + " [" + t.Name + " arguments]",
		Short:              "Run " + t.Name + " with the " + t.Name + " login of the current folder",
		Hidden:             true,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			self, _ := gitgen.Executable()
			real, err := t.Find(os.Getenv("PATH"), os.Getenv(t.ShimEnv), self)
			if err != nil {
				return err
			}
			env, target := t.env(args, os.Environ())
			if err := t.check(args, target, env); err != nil {
				return err
			}
			return execTool(real, append([]string{t.Name}, args...), env)
		},
	}
}

func (t folderTool) env(args, environ []string) ([]string, toolTarget) {
	c, res, err := current()
	if errors.Is(err, config.ErrNotFound) {
		return environ, toolTarget{}
	}
	if err != nil {
		return environ, toolTarget{err: fmt.Errorf("git-idm cannot read its config, so it cannot check the %s login: %w", t.Name, err)}
	}
	keepsOwnDir := len(args) > 0 && t.keepsOwnDir[args[0]]
	if got := envValue(environ, t.configEnv); got != "" && got != envValue(environ, t.markerEnv) && (keepsOwnDir || !t.ownsDir(c, got)) {
		return environ, toolTarget{}
	}
	id, ok := c.Identities[res.Identity]
	if !ok {
		return withEnv(environ, t.configEnv, ""), toolTarget{res: res, managed: true}
	}
	return withEnv(environ, t.configEnv, config.ExpandHome(t.configDir(id))), toolTarget{res: res, name: res.Identity, identity: id, managed: true}
}

func (t folderTool) check(args []string, target toolTarget, environ []string) error {
	if len(args) == 0 || t.unchecked[args[0]] || os.Getenv(t.checkEnv) == "0" {
		return nil
	}
	refuse := func(reason, fix string) error {
		msg := reason + ", so " + t.Name + " stops here"
		if fix != "" {
			msg += "\n  fix:       " + fix
		}
		return errors.New(msg + "\n  skip once: " + t.checkEnv + "=0 " + t.Name + " " + args[0] + " ...")
	}
	if target.err != nil {
		return refuse(target.err.Error(), "git-idm doctor")
	}
	if !target.managed {
		return nil
	}
	for _, key := range t.tokenEnvs {
		if envValue(environ, key) != "" {
			return refuse(fmt.Sprintf("%s is set: %s would use that token, not the %s login of %s", key, t.Name, t.Name, orNone(target.name)), "unset "+key)
		}
	}
	name, id := target.name, target.identity
	if name == "" {
		return refuse("no identity is bound to this folder", bindHint(target.res))
	}
	dir, want, login := t.configDir(id), t.expectedUser(id), t.loginFix(name, id)
	switch {
	case dir == "":
		return refuse(name+" has no "+t.Name+" login", login)
	case want == "":
		return refuse(fmt.Sprintf("%s has no %s, git-idm cannot check which account %s uses", name, t.userField, t.Name), login)
	}
	user := t.loggedInAs(dir)
	switch {
	case user == "":
		return refuse(fmt.Sprintf("%s is not logged in for %s (%s)", t.Name, name, dir), login)
	case !strings.EqualFold(user, want):
		return refuse(fmt.Sprintf("%s is logged in as %s, but %s uses %s", t.Name, user, name, want), login)
	}
	return nil
}

func (t folderTool) ownsDir(c *config.Config, dir string) bool {
	dir = filepath.Clean(dir)
	for _, id := range c.Identities {
		if own := t.configDir(id); own != "" && filepath.Clean(config.ExpandHome(own)) == dir {
			return true
		}
	}
	return false
}

func orNone(name string) string {
	if name == "" {
		return "this folder"
	}
	return name
}

func envValue(environ []string, key string) string {
	value := ""
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			value = v
		}
	}
	return value
}

func withEnv(environ []string, key, value string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		if !strings.HasPrefix(kv, key+"=") {
			out = append(out, kv)
		}
	}
	if value != "" {
		out = append(out, key+"="+value)
	}
	return out
}
