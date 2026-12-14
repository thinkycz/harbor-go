package services

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Only the laboratory bootstrap writes this registry. Hostnames never reach DNS.
type LabTarget struct {
	Port int            `json:"port"`
	User string         `json:"user"`
	HTTP map[string]int `json:"http"`
}

func Laboratory() bool { return os.Getenv("HARBOR_MODE") == "lab" }
func registry() (map[string]LabTarget, error) {
	var targets map[string]LabTarget
	data, err := os.ReadFile(filepath.Join(os.Getenv("HARBOR_DATA_DIR"), "lab.json"))
	if err != nil || json.Unmarshal(data, &targets) != nil {
		return nil, errors.New("register a disposable lab target first")
	}
	return targets, nil
}
func LabAddress(host, port string) (string, error) {
	targets, err := registry()
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(host, ".test") {
		for _, t := range targets {
			if n := t.HTTP[net.JoinHostPort(host, port)]; n > 1023 && n < 65536 {
				return net.JoinHostPort("127.0.0.1", strconv.Itoa(n)), nil
			}
		}
	}
	return "", errors.New("unregistered lab route")
}
func labSSH(c Connection) ([]string, error) {
	targets, err := registry()
	if err != nil {
		return nil, err
	}
	t, ok := targets[c.Host]
	if !ok || !regexp.MustCompile("^harbor-lab-[a-z0-9-]+$").MatchString(c.Host) || t.Port < 1024 || t.Port > 65535 ||
		!regexp.MustCompile("^[a-z_][a-z0-9_-]*$").MatchString(t.User) || t.User == "root" || c.KeyPath != "" || (c.Port != 0 && c.Port != 22 && c.Port != t.Port) || (c.Username != "" && c.Username != t.User) {
		return nil, errors.New("development connections require a registered lab alias, user and isolated identity")
	}
	dir := os.Getenv("HARBOR_DATA_DIR")
	for _, file := range []string{"identity", "known_hosts"} {
		info, err := os.Lstat(filepath.Join(dir, file))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return nil, errors.New("invalid lab identity or trust file")
		}
	}
	return []string{"-F", "/dev/null", "-oHostName=127.0.0.1", "-oHostKeyAlias=" + c.Host, "-oIdentityAgent=none", "-oIdentitiesOnly=yes", "-oGlobalKnownHostsFile=/dev/null", "-oUserKnownHostsFile=\"" + filepath.Join(dir, "known_hosts") + "\"", "-i", filepath.Join(dir, "identity"), "-l", t.User, "-p", strconv.Itoa(t.Port)}, nil
}
