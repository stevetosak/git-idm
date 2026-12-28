package main

import (
	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/gitgen"
	"github.com/stevetosak/git-idm/internal/importer"
	"github.com/stevetosak/git-idm/internal/shell"
)

const (
	ghConfigEnv = "GH_CONFIG_DIR"
	ghCheckEnv  = "GIT_IDM_GH_CHECK"
)

var ghTokenEnvs = []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}

var ghTool = folderTool{
	Tool:      gitgen.GH,
	configEnv: ghConfigEnv,
	markerEnv: shell.GHDirEnv,
	checkEnv:  ghCheckEnv,
	userField: "gh_user",
	tokenEnvs: ghTokenEnvs,
	unchecked: map[string]bool{
		"auth": true, "help": true, "version": true, "config": true, "completion": true,
		"--version": true, "--help": true, "-h": true,
	},
	configDir:    func(id config.Identity) string { return id.GHConfigDir },
	expectedUser: func(id config.Identity) string { return id.GHUser },
	loggedInAs:   importer.GHUserFromConfigDir,
	loginFix:     func(name string, _ config.Identity) string { return "git-idm login " + name },
}
