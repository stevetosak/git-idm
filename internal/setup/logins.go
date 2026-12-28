package setup

import (
	"strings"

	"github.com/stevetosak/git-idm/internal/config"
	"github.com/stevetosak/git-idm/internal/importer"
)

type SavedLogin struct {
	User   string
	Dir    string
	UsedBy []string
}

func (l SavedLogin) label() string {
	where := l.Dir
	if len(l.UsedBy) > 0 {
		where += ", used by " + strings.Join(l.UsedBy, ", ")
	}
	return "Use " + l.User + " (" + where + ")"
}

func ExistingLogins(c *config.Config, extraDirs ...string) []SavedLogin {
	return savedLogins(c, func(id config.Identity) string { return id.GHConfigDir }, importer.GHUserFromConfigDir, extraDirs)
}

func savedLogins(c *config.Config, dirOf func(config.Identity) string, userOf func(dir string) string, extraDirs []string) []SavedLogin {
	var logins []SavedLogin
	index := map[string]int{}
	add := func(dir, usedBy string) {
		dir = config.ContractHome(config.ExpandHome(dir))
		i, ok := index[dir]
		if !ok {
			user := userOf(dir)
			if user == "" {
				return
			}
			i = len(logins)
			index[dir] = i
			logins = append(logins, SavedLogin{User: user, Dir: dir})
		}
		if usedBy != "" {
			logins[i].UsedBy = append(logins[i].UsedBy, usedBy)
		}
	}
	for _, name := range c.Names() {
		if dir := dirOf(c.Identities[name]); dir != "" {
			add(dir, name)
		}
	}
	for _, dir := range extraDirs {
		add(dir, "")
	}
	return logins
}
