package actions

import (
	"app/models"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Detection struct {
	Spec         models.Plan `json:"spec"`
	Revision     string      `json:"revision"`
	Health       string      `json:"health"`
	Requirements []string    `json:"requirements"`
}

func Detect(dir string, server int64, domain string) (Detection, error) {
	var d Detection
	invalid := errors.New("Choose a local Git repository with a supported runtime, branch and SSH origin")
	home, _ := os.UserHomeDir()
	home, err := filepath.EvalSymlinks(home)
	if err != nil || home == "" {
		return d, invalid
	}
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || !filepath.IsAbs(real) || !strings.HasPrefix(real, home+"/Developer/") {
		return d, invalid
	}
	root, e := os.OpenRoot(real)
	if e != nil {
		return d, invalid
	}
	defer root.Close()
	read := func(name string) string {
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return ""
		}
		data, _ := root.ReadFile(name)
		return string(data)
	}
	origin := regexp.MustCompile(`(?m)^\[remote "origin"\]\s+url\s*=\s*(\S+)`).FindStringSubmatch(read(".git/config"))
	branch, ok := strings.CutPrefix(strings.TrimSpace(read(".git/HEAD")), "ref: refs/heads/")
	if len(origin) != 2 || !ok || !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./-]*$`).MatchString(branch) || strings.Contains(branch, "..") {
		return d, invalid
	}
	d.Revision = strings.TrimSpace(read(".git/refs/heads/" + branch))
	if !shaPattern.MatchString(d.Revision) {
		return Detection{}, invalid
	}
	name := filepath.Base(real)
	user := regexp.MustCompile("[^a-z0-9_]").ReplaceAllString(strings.ToLower(name), "_")
	if len(user) > 26 {
		user = user[:26]
	}
	repo := strings.Replace(origin[1], "https://github.com/", "git@github.com:", 1)
	if !regexp.MustCompile(`^git@[a-zA-Z0-9.-]+:[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`).MatchString(repo) {
		return Detection{}, invalid
	}
	p := models.Plan{ServerID: server, Name: name, Domain: domain, Owner: user, Root: "/var/www/" + user + "/" + user, Repo: repo, Branch: branch, TLS: true, Instances: 1}
	d.Health = "/"
	var pkg struct{ Dependencies, DevDependencies map[string]string }
	_ = json.Unmarshal([]byte(read("package.json")), &pkg)
	switch {
	case strings.Contains(read("go.mod"), "go.laravel.com"):
		p.Kind = "Laravel Go"
		d.Health = "/up"
		p.SQLite = strings.Contains(read("go.mod"), "sqlite")
		if strings.Contains(read(".env.example"), "postgres://") || strings.Contains(read(".env.example"), "DB_CONNECTION=pgsql") {
			p.Kind = "Laravel Go + PostgreSQL"
			p.SQLite = false
		}
		d.Requirements = []string{"Go build", "systemd", "Verify database, workers and scheduler"}
	case read("artisan") != "" && strings.Contains(read("composer.json"), "laravel/framework"):
		p.Kind = "Laravel PHP"
		p.PHP = "8.4"
		p.Database = true
		d.Requirements = []string{"Composer", "PHP-FPM", "public/", "Verify database and queue requirements"}
	case pkg.Dependencies["next"] != "" || pkg.DevDependencies["next"] != "":
		p.Kind = "Next.js"
		p.Static = regexp.MustCompile(`output\s*:\s*['"]export['"]`).MatchString(read("next.config.js") + read("next.config.ts") + read("next.config.mjs"))
		d.Requirements = []string{"Node.js", "npm ci", "npm run build"}
	case read("index.html") != "":
		p.Kind = "Static site"
		if pkg.DevDependencies["vite"] != "" {
			p.Output = "dist"
		}
	default:
		return d, invalid
	}
	if _, err := root.Lstat("harbor.yaml"); err == nil {
		seen := map[string]bool{}
		for _, line := range strings.Split(read("harbor.yaml"), "\n") {
			if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, ": ")
			v = strings.TrimSpace(v)
			if !ok || seen[k] {
				return Detection{}, invalid
			}
			seen[k] = true
			switch {
			case k == "version" && v == "1":
			case k == "domain" && regexp.MustCompile(`^[a-z0-9.-]+$`).MatchString(v):
				if p.Domain == "" {
					p.Domain = v
				}
			case k == "php" && p.Kind == "Laravel PHP" && regexp.MustCompile(`^8\.[0-9]$`).MatchString(v):
				p.PHP = v
			case k == "scheduler" && (v == "true" || v == "false"):
				p.Scheduler = v == "true"
			case k == "workers" && regexp.MustCompile("^[0-8]$").MatchString(v):
				p.Workers = int(v[0] - '0')
			case k == "postgres" && v == "true" && p.Kind == "Laravel Go":
				p.Kind = "Laravel Go + PostgreSQL"
				p.SQLite = false
			default:
				return Detection{}, errors.New("Unsupported harbor.yaml setting. Use the fixed version 1 fields only")
			}
		}
		if !seen["version"] {
			return Detection{}, invalid
		}
	}
	d.Spec = p
	return d, nil
}
