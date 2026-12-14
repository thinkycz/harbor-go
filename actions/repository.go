package actions

import (
	"regexp"
	"strings"
)

var originPattern = regexp.MustCompile(`^(?:git@([A-Za-z0-9.-]+):|(?:https://|ssh://git@)([A-Za-z0-9.-]+)/)([A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+)$`)
var hostLabel = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func Repository(raw string) string {
	m := originPattern.FindStringSubmatch(raw)
	if m == nil || len(raw) > 512 {
		return ""
	}
	host := strings.ToLower(m[1] + m[2])
	for _, part := range strings.Split(host, ".") {
		if !hostLabel.MatchString(part) {
			return ""
		}
	}
	for _, part := range strings.Split(m[3], "/") {
		if part == "." || part == ".." || part == ".git" || strings.HasPrefix(part, "-") {
			return ""
		}
	}
	return "git@" + host + ":" + m[3]
}
func SameRepository(a, b string) bool {
	x, y := Repository(a), Repository(b)
	return x != "" && strings.TrimSuffix(x, ".git") == strings.TrimSuffix(y, ".git")
}

func RepositoryProvider(repo string) (string, string) {
	host, path, _ := strings.Cut(strings.TrimPrefix(Repository(repo), "git@"), ":")
	base := "https://" + host + "/" + strings.TrimSuffix(path, ".git")
	switch {
	case host == "github.com":
		return "GitHub", base + "/settings/keys"
	case strings.HasPrefix(host, "gitlab."):
		return "GitLab", base + "/-/settings/repository#js-deploy-keys-settings"
	}
	return "Git", ""
}
