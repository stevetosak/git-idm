package azauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/stevetosak/git-idm/internal/config"
)

const (
	ConfigEnv = "AZURE_CONFIG_DIR"

	devOpsHost         = "dev.azure.com"
	legacyHostSuffix   = ".visualstudio.com"
	devOpsResource     = "499b84ac-1321-427f-aa17-267ca6975798"
	maxProfileFileSize = 4 << 20
)

var (
	CredentialURLs = []string{"https://" + devOpsHost, "https://*" + legacyHostSuffix}
	Timeout        = 60 * time.Second
	utf8BOM        = []byte("\xef\xbb\xbf")

	sshHosts           = map[string]bool{"ssh.dev.azure.com": true, "vs-ssh.visualstudio.com": true}
	sshRepoPathPattern = regexp.MustCompile(`^/?v3/([A-Za-z0-9._%-]+)/([A-Za-z0-9._%-]+)/([A-Za-z0-9._%-]+)/?$`)
)

func IsHost(host string) bool {
	host = strings.ToLower(host)
	return host == devOpsHost || strings.HasSuffix(host, legacyHostSuffix)
}

func IsSSHHost(host string) bool {
	return sshHosts[strings.ToLower(host)]
}

func HTTPSRemote(sshRepoPath string) string {
	m := sshRepoPathPattern.FindStringSubmatch(sshRepoPath)
	if m == nil {
		return ""
	}
	return "https://" + devOpsHost + "/" + m[1] + "/" + m[2] + "/_git/" + m[3]
}

func CredentialKeyApplies(urlPattern string) bool {
	urlPattern = strings.ToLower(urlPattern)
	return strings.Contains(urlPattern, devOpsHost) || strings.Contains(urlPattern, legacyHostSuffix)
}

func Installed() string {
	path, err := exec.LookPath("az")
	if err != nil {
		return ""
	}
	return path
}

func UserFromConfigDir(dir string) string {
	path := filepath.Join(config.ExpandHome(dir), "azureProfile.json")
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxProfileFileSize {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var profile struct {
		Subscriptions []struct {
			IsDefault bool `json:"isDefault"`
			User      struct {
				Name string `json:"name"`
			} `json:"user"`
		} `json:"subscriptions"`
	}
	if err := json.Unmarshal(bytes.TrimPrefix(data, utf8BOM), &profile); err != nil {
		return ""
	}
	for _, s := range profile.Subscriptions {
		if s.IsDefault {
			return s.User.Name
		}
	}
	return ""
}

func Token(az, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, az, "account", "get-access-token", "--resource", devOpsResource,
		"--query", "accessToken", "--output", "tsv", "--only-show-errors")
	cmd.Env = append(os.Environ(), ConfigEnv+"="+config.ExpandHome(dir))
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", fmt.Errorf("no answer in %s", Timeout)
	}
	if err != nil {
		if line, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n"); line != "" {
			return "", errors.New(line)
		}
		return "", err
	}
	token := strings.TrimSpace(string(out))
	if token == "" || strings.ContainsAny(token, " \t\r\n\x00") {
		return "", errors.New("unexpected answer from az account get-access-token")
	}
	return token, nil
}
