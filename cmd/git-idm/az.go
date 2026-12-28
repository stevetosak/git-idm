package main

import (
	"github.com/stevetosak/git-idm/internal/azauth"
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/gitgen"
	"github.com/stevetosak/git-idm/internal/shell"
)

const (
	azCheckEnv = "GIT_IDM_AZ_CHECK"
	azTokenEnv = "AZURE_DEVOPS_EXT_PAT"
)

var azTool = folderTool{
	Tool:      gitgen.AZ,
	configEnv: azauth.ConfigEnv,
	markerEnv: shell.AzDirEnv,
	checkEnv:  azCheckEnv,
	userField: "az_user",
	tokenEnvs: []string{azTokenEnv},
	unchecked: map[string]bool{
		"login": true, "logout": true, "version": true, "upgrade": true, "config": true, "configure": true, "extension": true,
		"--version": true, "--help": true, "-h": true,
	},
	keepsOwnDir:  map[string]bool{"login": true, "logout": true},
	configDir:    func(id config.Identity) string { return id.AzConfigDir },
	expectedUser: func(id config.Identity) string { return id.AzUser },
	loggedInAs:   azauth.UserFromConfigDir,
	loginFix:     azLoginFix,
}

func azLoginFix(name string, id config.Identity) string {
	if id.AzConfigDir == "" || id.AzUser == "" {
		return "git-idm edit " + name + " --az-user <account> --az-config-dir <folder>"
	}
	return azLogin(id)
}

func azLogin(id config.Identity) string {
	return azauth.ConfigEnv + "=" + id.AzConfigDir + " az login --allow-no-subscriptions"
}
