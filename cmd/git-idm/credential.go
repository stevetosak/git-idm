package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/stevetosak/git-idm/internal/azauth"
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/gitgen"
)

const credentialLimit = 64 << 10

var azureToken = azauth.Token

var runGHCredential = func(gh, configDir string, input []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, "auth", "git-credential", "get")
	env := withEnv(os.Environ(), ghConfigEnv, configDir)
	for _, key := range ghTokenEnvs {
		env = withEnv(env, key, "")
	}
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stderr = io.Discard
	return cmd.Output()
}

func newCredentialCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "credential <identity> <get|store|erase>",
		Short:  "Git credential helper that gives only the identity's GitHub account",
		Hidden: true,
		Args:   cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCredential(cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), args[0], args[1])
		},
	}
}

type credentialStop struct {
	reason, fix string
}

func (s *credentialStop) Error() string {
	return s.reason
}

func runCredential(in io.Reader, out, errOut io.Writer, name, action string) error {
	input, _ := io.ReadAll(io.LimitReader(in, credentialLimit))
	attrs := readCredential(bytes.NewReader(input))
	azure := azauth.IsHost(attrs["host"])
	if (attrs["host"] != "github.com" && !azure) || (attrs["protocol"] != "" && attrs["protocol"] != "https") {
		return nil
	}
	switch action {
	case "erase":
		if azure {
			printRefusedAzureToken(errOut, name)
		} else {
			printRefusedToken(errOut, name)
		}
		return nil
	case "get":
	default:
		return nil
	}
	id, err := credentialIdentity(name)
	var result map[string]string
	switch {
	case err != nil:
	case azure:
		result, err = azureCredential(name, id, attrs)
	default:
		result, err = githubCredential(name, id, input)
	}
	var stop *credentialStop
	if errors.As(err, &stop) {
		fmt.Fprintf(errOut, "git-idm: %s, so git stops here\n  fix: %s\n", stop.reason, stop.fix)
		fmt.Fprintln(errOut, agentHint)
		fmt.Fprintln(out, "quit=1")
		return nil
	}
	for _, key := range []string{"protocol", "host", "username", "password"} {
		if v := result[key]; v != "" && !strings.ContainsAny(v, "\n\x00") {
			fmt.Fprintf(out, "%s=%s\n", key, v)
		}
	}
	return nil
}

func credentialIdentity(name string) (config.Identity, error) {
	if name == "" {
		return config.Identity{}, &credentialStop{"no identity is bound to this folder", "git-idm bind"}
	}
	if config.ValidateIdentityName(name) != nil {
		return config.Identity{}, &credentialStop{fmt.Sprintf("identity name %q is not valid", name), "git-idm apply"}
	}
	c, err := config.Load()
	if err != nil {
		return config.Identity{}, &credentialStop{"git-idm cannot read its config", "git-idm doctor"}
	}
	id, ok := c.Identities[name]
	if !ok {
		return config.Identity{}, &credentialStop{name + " does not exist any more", "git-idm apply"}
	}
	return id, nil
}

func githubCredential(name string, id config.Identity, input []byte) (map[string]string, error) {
	login := "git-idm login " + name
	switch {
	case id.GHConfigDir == "":
		return nil, &credentialStop{name + " has no gh login, git-idm cannot give a GitHub account for it", login}
	case id.GHUser == "":
		return nil, &credentialStop{name + " has no gh_user, git-idm cannot check the GitHub account", login}
	}
	gh := gitgen.RealGH()
	if gh == "" {
		return nil, &credentialStop{"gh is not installed or not in PATH", "install gh, then " + login}
	}
	output, err := runGHCredential(gh, config.ExpandHome(id.GHConfigDir), input)
	result := readCredential(bytes.NewReader(output))
	switch {
	case err != nil || result["password"] == "":
		return nil, &credentialStop{fmt.Sprintf("gh has no token for %s (%s)", name, id.GHConfigDir), login}
	case !strings.EqualFold(result["username"], id.GHUser):
		return nil, &credentialStop{fmt.Sprintf("gh gives a token of %s, but %s uses %s", result["username"], name, id.GHUser), login}
	}
	return result, nil
}

func azureCredential(name string, id config.Identity, attrs map[string]string) (map[string]string, error) {
	edit := "git-idm edit " + name + " --az-user <account> --az-config-dir <folder>"
	switch {
	case id.AzConfigDir == "":
		return nil, &credentialStop{name + " has no az login, git-idm cannot give an Azure account for it", edit}
	case id.AzUser == "":
		return nil, &credentialStop{name + " has no az_user, git-idm cannot check the Azure account", edit}
	}
	login := azLogin(id)
	az := azauth.Installed()
	if az == "" {
		return nil, &credentialStop{"az is not installed or not in PATH", "install the Azure CLI, then " + login}
	}
	user := azauth.UserFromConfigDir(id.AzConfigDir)
	switch {
	case user == "":
		return nil, &credentialStop{fmt.Sprintf("az is not logged in for %s (%s)", name, id.AzConfigDir), login}
	case !strings.EqualFold(user, id.AzUser):
		return nil, &credentialStop{fmt.Sprintf("az is logged in as %s, but %s uses %s", user, name, id.AzUser), login}
	}
	token, err := azureToken(az, id.AzConfigDir)
	if err != nil {
		return nil, &credentialStop{fmt.Sprintf("az has no token for %s (%v)", name, err), login}
	}
	return map[string]string{"protocol": "https", "host": attrs["host"], "username": user, "password": token}, nil
}

func azLogin(id config.Identity) string {
	return azauth.ConfigEnv + "=" + id.AzConfigDir + " az login --allow-no-subscriptions"
}

func printRefusedAzureToken(w io.Writer, name string) {
	c, err := config.Load()
	if err != nil {
		return
	}
	id, ok := c.Identities[name]
	if !ok || id.AzConfigDir == "" {
		return
	}
	fmt.Fprintf(w, "git-idm: Azure DevOps refused the token of %s (%s). Check that this account can use the organization, or log in again: %s\n", name, id.AzUser, azLogin(id))
}

func newCredentialHintCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "credential-hint <identity> <action>",
		Hidden: true,
		Args:   cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, action := args[0], args[1]
			if action != "erase" {
				return nil
			}
			attrs := readCredential(cmd.InOrStdin())
			if attrs["host"] != "" && attrs["host"] != "github.com" {
				return nil
			}
			printRefusedToken(cmd.ErrOrStderr(), name)
			return nil
		},
	}
}

func printRefusedToken(w io.Writer, name string) {
	if config.ValidateIdentityName(name) != nil {
		return
	}
	account := ""
	if c, err := config.Load(); err == nil {
		id, ok := c.Identities[name]
		if !ok {
			return
		}
		if id.GHUser != "" {
			account = " (" + id.GHUser + ")"
		}
	}
	fmt.Fprintf(w, "git-idm: GitHub refused the token of %s%s. Log in again: git-idm login %s\n", name, account, name)
}

func readCredential(r io.Reader) map[string]string {
	attrs := map[string]string{}
	scanner := bufio.NewScanner(io.LimitReader(r, credentialLimit))
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			break
		}
		if key, value, ok := strings.Cut(line, "="); ok {
			attrs[key] = value
		}
	}
	return attrs
}
