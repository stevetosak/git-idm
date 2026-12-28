package setup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/stevetosak/git-idm/internal/azauth"
	"github.com/stevetosak/git-idm/internal/config"
)

var errNoAz = errors.New("az is not installed (https://learn.microsoft.com/cli/azure/install-azure-cli)")

var azureLoginFiles = []string{"msal_token_cache.json", "msal_token_cache.bin", "service_principal_entries.json", "service_principal_entries.bin", "clouds.config", "azureProfile.json"}

type AzureAccess struct {
	Login  func(name string) (user, dir string, err error)
	Logout func(dir string)
	Verify func(dir string) (user string, err error)
	Logins []SavedLogin
}

func (e *Executor) AzureAccess(c *config.Config, loginName func(name string) string) *AzureAccess {
	if e.Tools.AZ == "" {
		return nil
	}
	return &AzureAccess{
		Login:  func(name string) (string, string, error) { return e.AzureLogin(loginName(name)) },
		Logout: e.DeleteAzureLogin,
		Verify: e.AzureAccount,
		Logins: SavedAzureLogins(c, e.savedAzureDirs()...),
	}
}

func SavedAzureLogins(c *config.Config, extraDirs ...string) []SavedLogin {
	return savedLogins(c, func(id config.Identity) string { return id.AzConfigDir }, azauth.UserFromConfigDir, extraDirs)
}

func (e *Executor) savedAzureDirs() []string {
	dirs, _ := filepath.Glob(filepath.Join(e.AzureRoot(), "*"))
	return dirs
}

func (e *Executor) AzureRoot() string {
	return filepath.Join(e.ConfigDir, "az")
}

func (e *Executor) AzureLoginDir(name string) string {
	return filepath.Join(e.AzureRoot(), name)
}

func (e *Executor) AzureLogin(name string) (string, string, error) {
	dir := e.AzureLoginDir(name)
	if fileExists(dir) {
		return "", "", fmt.Errorf("%s already exists", config.ContractHome(dir))
	}
	user, _, err := e.AzureRelogin(dir, nil)
	if err != nil {
		e.DeleteAzureLogin(dir)
		return "", "", err
	}
	return user, config.ContractHome(dir), nil
}

func (e *Executor) AzureRelogin(dir string, accept func(user string) (bool, error)) (string, bool, error) {
	if e.Tools.AZ == "" {
		return "", false, errNoAz
	}
	dir = config.ExpandHome(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	scratch, err := os.MkdirTemp(dir, ".git-idm-login-")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(scratch)
	if err := copyAzureFiles(dir, scratch, append([]string{"config"}, azureLoginFiles...)); err != nil {
		return "", false, err
	}
	fmt.Fprintln(e.Out, "\n  Your browser opens. Log in with the Azure account for this identity.")
	if err := e.interactive(e.az(scratch, "login", "--allow-no-subscriptions", "--output", "none")); err != nil {
		return "", false, fmt.Errorf("az login: %w", err)
	}
	user, err := e.AzureAccount(scratch)
	if err != nil {
		return "", false, err
	}
	if accept != nil {
		if ok, err := accept(user); err != nil || !ok {
			return user, false, err
		}
	}
	if err := copyAzureFiles(scratch, dir, azureLoginFiles); err != nil {
		return user, false, err
	}
	fmt.Fprintf(e.Out, "  ✓ logged in to Azure as %s\n\n", user)
	return user, true, nil
}

func copyAzureFiles(from, to string, patterns []string) error {
	for _, pattern := range patterns {
		files, _ := filepath.Glob(filepath.Join(from, pattern))
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			target := filepath.Join(to, filepath.Base(file))
			if err := os.WriteFile(target+".new", data, 0o600); err != nil {
				return err
			}
			if err := os.Rename(target+".new", target); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Executor) AzureAccount(dir string) (string, error) {
	if e.Tools.AZ == "" {
		return "", errNoAz
	}
	user := azauth.UserFromConfigDir(dir)
	if user == "" {
		return "", fmt.Errorf("az is not logged in (%s)", dir)
	}
	if _, err := azauth.Token(e.Tools.AZ, dir); err != nil {
		return "", fmt.Errorf("az gives no Azure DevOps token for %s: %w", user, err)
	}
	return user, nil
}

func (e *Executor) IsManagedAzureDir(dir string) bool {
	return dir != "" && filepath.Dir(filepath.Clean(config.ExpandHome(dir))) == filepath.Clean(e.AzureRoot())
}

func (e *Executor) DeleteAzureLogin(dir string) {
	if e.IsManagedAzureDir(dir) {
		os.RemoveAll(config.ExpandHome(dir))
	}
}

func (e *Executor) az(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command(e.Tools.AZ, args...)
	cmd.Env = append(os.Environ(), azauth.ConfigEnv+"="+config.ExpandHome(dir))
	return cmd
}

func (w *Wizard) AskAzure(name string) (Plan, error) {
	p := Plan{Name: name}
	_, err := w.chooseAzure(&p, nil, []Choice{{"skip", "Skip"}}, "login", "")
	return p, err
}

func (w *Wizard) chooseAzure(p *Plan, head, tail []Choice, value, exclude string) (string, error) {
	if w.Azure == nil {
		return "", nil
	}
	choices := append(append([]Choice{}, head...), Choice{"login", "Log in now (opens the browser)"})
	for _, l := range w.Azure.Logins {
		if exclude == "" || config.ExpandHome(l.Dir) != config.ExpandHome(exclude) {
			choices = append(choices, Choice{"use:" + l.Dir, l.label()})
		}
	}
	choices = append(choices, tail...)
	description := "For Azure DevOps repos and the az command. git-idm keeps this login separate from your other az accounts."
	for {
		pick, err := w.Prompt.Select("Azure account", description, choices, value)
		if err != nil {
			return "", err
		}
		dir, use := strings.CutPrefix(pick, "use:")
		switch {
		case use:
			user, err := w.Azure.Verify(dir)
			if err == nil {
				p.AzUser, p.AzConfigDir, p.NewAzLogin = user, dir, false
				return pick, nil
			}
			description = "The login in " + dir + " does not work: " + err.Error() + "\nLog in now, pick another login, or skip."
		case pick == "login":
			user, dir, err := w.Azure.Login(p.Name)
			if err == nil {
				p.AzUser, p.AzConfigDir, p.NewAzLogin = user, dir, true
				return pick, nil
			}
			description = "Login failed: " + err.Error() + "\nTry again, or skip and log in later."
		default:
			return pick, nil
		}
	}
}

func (e *Editor) askAzure(p *Plan) error {
	before := *p
	var head, tail []Choice
	if p.AzUser != "" || p.AzConfigDir != "" {
		head = []Choice{{"keep", "Keep " + azLabel(*p)}}
		tail = []Choice{{"remove", "No Azure account"}}
	} else {
		tail = []Choice{{"keep", "Skip"}}
	}
	pick, err := e.wizard().chooseAzure(p, head, tail, "keep", p.AzConfigDir)
	if err != nil || pick == "keep" {
		return err
	}
	if pick == "remove" {
		p.AzUser, p.AzConfigDir, p.NewAzLogin = "", "", false
	}
	if before.NewAzLogin && before.AzConfigDir != p.AzConfigDir {
		e.Azure.Logout(before.AzConfigDir)
	}
	return nil
}

func azLabel(p Plan) string {
	if p.AzConfigDir == "" {
		return "none"
	}
	user := p.AzUser
	if user == "" {
		user = "unknown account"
	}
	return user + " (" + p.AzConfigDir + ")"
}
