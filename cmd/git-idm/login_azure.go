package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/setup"
)

func azureLogin(cmd *cobra.Command, c *config.Config, name string, ex *setup.Executor) error {
	if ex.Tools.AZ == "" {
		return fmt.Errorf("az is not installed (https://learn.microsoft.com/cli/azure/install-azure-cli)")
	}
	if c.Identities[name].AzConfigDir == "" {
		return firstAzureLogin(cmd, c, name, ex)
	}
	return azureRelogin(cmd, c, name, ex)
}

func azureRelogin(cmd *cobra.Command, c *config.Config, name string, ex *setup.Executor) error {
	out := cmd.OutOrStdout()
	id := c.Identities[name]
	shared := identitiesUsing(c, azTool.configDir, id.AzConfigDir)
	fmt.Fprintf(out, "Log in to Azure again for %s (%s).\n", name, id.AzConfigDir)
	if id.AzUser != "" {
		fmt.Fprintf(out, "Use the account %s in the browser.\n", id.AzUser)
	}
	if len(shared) > 1 {
		fmt.Fprintf(out, "This login is also used by %s.\n", strings.Join(without(shared, name), ", "))
	}
	user, used, err := ex.AzureRelogin(id.AzConfigDir, func(user string) (bool, error) {
		if id.AzUser == "" || strings.EqualFold(user, id.AzUser) {
			return true, nil
		}
		return confirmOtherAccount(cmd, user, id.AzUser, shared)
	})
	if err != nil {
		return fmt.Errorf("login failed, nothing was changed: %w", err)
	}
	if !used {
		fmt.Fprintf(out, "the login of %s was not kept, %s still uses %s\n", user, name, id.AzUser)
		return nil
	}
	for _, n := range shared {
		other := c.Identities[n]
		other.AzUser = user
		c.Identities[n] = other
	}
	if err := c.Save(); err != nil {
		return err
	}
	fmt.Fprintf(out, "✓ %s uses the Azure account %s\n", strings.Join(shared, ", "), user)
	return nil
}

func firstAzureLogin(cmd *cobra.Command, c *config.Config, name string, ex *setup.Executor) error {
	out := cmd.OutOrStdout()
	prompter, err := newPrompter(cmd)
	if err != nil {
		return fmt.Errorf("%s has no Azure account and login asks questions, run it in a terminal", name)
	}
	w := setup.Wizard{Prompt: prompter, Config: c, Azure: ex.AzureAccess(c, freeAzureName(ex))}
	plan, err := w.AskAzure(name)
	if errors.Is(err, setup.ErrAborted) || (err == nil && plan.AzUser == "") {
		fmt.Fprintln(out, "nothing was changed")
		return nil
	}
	if err != nil {
		return err
	}
	first := !usesAzureAnywhere(c)
	id := c.Identities[name]
	id.AzUser, id.AzConfigDir = plan.AzUser, plan.AzConfigDir
	c.Identities[name] = id
	if err := c.Save(); err != nil {
		if plan.NewAzLogin {
			ex.DeleteAzureLogin(plan.AzConfigDir)
		}
		return err
	}
	if err := applyConfig(io.Discard, c); err != nil {
		return err
	}
	fmt.Fprintf(out, "✓ %s uses the Azure account %s (%s)\n", name, plan.AzUser, id.AzConfigDir)
	if first {
		printFirstAzureNote(out, c, name)
	}
	return nil
}

func usesAzureAnywhere(c *config.Config) bool {
	return azTool.Used(c)
}

func printFirstAzureNote(out io.Writer, c *config.Config, name string) {
	if len(c.Identities) > 1 {
		fmt.Fprintf(out, "  i az and Azure DevOps now stop in the folders of the other identities, only %s has an Azure account\n", name)
	}
}

func freeAzureName(ex *setup.Executor) func(string) string {
	return func(name string) string { return freeDirName(ex.AzureLoginDir, name) }
}
