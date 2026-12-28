package doctor

import (
	"errors"
	"fmt"
	"strings"

	"github.com/stevetosak/git-idm/internal/azauth"
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/gitgen"
)

func azureLoginChecks(name string, id config.Identity, tokens map[string]tokenResult) []Check {
	if id.AzConfigDir == "" && id.AzUser == "" {
		return nil
	}
	check := func(level Level, fix, format string, args ...any) []Check {
		return []Check{{Level: level, Text: name + ": " + fmt.Sprintf(format, args...), Fix: fix}}
	}
	login := "git-idm login " + name + " --azure"
	user := azauth.UserFromConfigDir(id.AzConfigDir)
	token, checked := tokens[config.ExpandHome(id.AzConfigDir)]
	var dead *azauth.LoginError
	switch {
	case id.AzConfigDir == "":
		return check(Fail, login, "the Azure account %s has no az login folder", id.AzUser)
	case user == "":
		return check(Fail, login, "az is not logged in (%s)", id.AzConfigDir)
	case id.AzUser == "":
		return check(Fail, login, "az is logged in as %s, but the config has no Azure account", user)
	case !strings.EqualFold(user, id.AzUser):
		return check(Fail, login, "az is logged in as %s, config expects %s", user, id.AzUser)
	case !checked:
		return check(OK, "", "az logged in as %s", user)
	case errors.Is(token.err, azauth.ErrNotInstalled):
		return check(Fail, "install the Azure CLI", "%v, git gets no token for Azure DevOps", token.err)
	case errors.As(token.err, &dead):
		return check(Fail, login, "the az login of %s does not work any more: %s", user, dead.Reason)
	case token.err != nil:
		return check(Warn, "", "az logged in as %s, but the token could not be checked: %v", user, token.err)
	}
	return check(OK, "", "az logged in as %s, az gives a token for Azure DevOps", user)
}

func defaultAzureChecks(c *config.Config) []Check {
	user := azauth.UserFromConfigDir(azauth.DefaultConfigDir())
	if user == "" || !gitgen.UsesAzure(c) {
		return nil
	}
	return []Check{{Level: Info, Text: fmt.Sprintf("the default az folder %s is logged in as %s: an az that skips git-idm acts as %s", azauth.DefaultConfigDir(), user, user)}}
}
