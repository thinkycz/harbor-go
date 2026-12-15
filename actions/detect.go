package actions

import (
	"app/models"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type Detection struct {
	Compatibility                                                               []Requirement `json:"compatibility,omitempty"`
	fixedPHP, explicitMailpit, previewEligible                                  bool
	appName                                                                     string
	phpConstraint, nodeConstraint, nodeEngines, goConstraint, managerConstraint string
	Provider                                                                    string      `json:"provider"`
	DeployKeysURL                                                               string      `json:"deployKeysURL,omitempty"`
	MissingKeys                                                                 []string    `json:"missingKeys,omitempty"`
	Spec                                                                        models.Plan `json:"spec"`
	Revision                                                                    string      `json:"revision"`
	Health                                                                      string      `json:"health"`
	Requirements                                                                []string    `json:"requirements"`
}

func Detect(dir string, server int64, domain string) (Detection, error) {
	return DetectForServer(dir, models.Server{ID: server}, domain, "")
}

const ProductionProfile = "laravel-production-v1"

func DetectForServer(dir string, s models.Server, domain, environment string) (Detection, error) {
	return detectSite(dir, s, domain, environment, "", "")
}
func detectSite(dir string, s models.Server, domain, environment, php, profile string) (Detection, error) {
	server := s.ID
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
	if d.Revision == "" {
		for _, line := range strings.Split(read(".git/packed-refs"), "\n") {
			if hash, ref, ok := strings.Cut(line, " "); ok && ref == "refs/heads/"+branch {
				d.Revision = hash
				break
			}
		}
	}
	if !shaPattern.MatchString(d.Revision) {
		return Detection{}, invalid
	}
	name := filepath.Base(real)
	user := regexp.MustCompile("[^a-z0-9_]").ReplaceAllString(strings.ToLower(name), "_")
	if len(user) > 26 {
		user = user[:26]
	}
	repo := Repository(origin[1])
	if repo == "" {
		return Detection{}, invalid
	}
	d.Provider, d.DeployKeysURL = RepositoryProvider(repo)
	p := models.Plan{Revision: d.Revision, ServerID: server, Name: name, Domain: domain, Owner: user, Root: "/var/www/" + user + "/" + user, Repo: repo, Branch: branch, TLS: true, Instances: 1}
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
		if m := regexp.MustCompile(`(?m)^APP_NAME=["']?([A-Za-z0-9][A-Za-z0-9 ._-]{0,79})["']?\r?$`).FindStringSubmatch(read(".env.example")); len(m) == 2 && m[1] != "Laravel" {
			d.appName = m[1]
		}

		p.Database = true
		d.Requirements = []string{"Composer", "PHP-FPM", "public/", "Verify database and queue requirements"}
	case pkg.Dependencies["next"] != "" || pkg.DevDependencies["next"] != "":
		p.Kind = "Next.js"
		p.Static = regexp.MustCompile(`output\s*:\s*['"]export['"]`).MatchString(read("next.config.js") + read("next.config.ts") + read("next.config.mjs"))
		d.Requirements = []string{"Node.js"}
	case read("index.html") != "":
		p.Kind = "Static site"
		if pkg.DevDependencies["vite"] != "" {
			p.Output = "dist"
		}
	default:
		return d, invalid
	}
	privatePreview := false
	seen := map[string]bool{}
	if _, err := root.Lstat("harbor.yaml"); err == nil {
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
			case k == "profile" && v == ProductionProfile:
				p.Profile = v
			case k == "domain" && regexp.MustCompile(`^[a-z0-9.-]+$`).MatchString(v):
				if p.Domain == "" {
					p.Domain = v
				}
			case k == "environment" && p.Kind == "Laravel PHP" && (v == "development" || v == "staging" || v == "production"):
				p.Environment = v
			case k == "node" && regexp.MustCompile(`^[1-9][0-9]$`).MatchString(v):
				p.Node = v
			case k == "privatePreview" && (v == "true" || v == "false"):
				privatePreview = v == "true"
			case k == "mailpit" && (v == "true" || v == "false"):
				p.Mailpit = v == "true"
			case k == "meilisearch" && (v == "true" || v == "false"):
				p.Meilisearch = v == "true"
			case k == "php" && p.Kind == "Laravel PHP" && regexp.MustCompile(`^8\.[0-9]$`).MatchString(v):
				p.PHP = v
				d.fixedPHP = true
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
	if p.Kind == "Laravel PHP" {
		if p.Environment == "" {
			p.Environment = s.Environment
		}
		if environment != "" {
			p.Environment = environment
		}
		d.explicitMailpit = seen["mailpit"]
		d.previewEligible = (p.Environment == "" || p.Environment == "production") && existsRegular(root, "composer.lock") && existsRegular(root, "package-lock.json") && (!seen["workers"] || p.Workers > 0) && (!seen["scheduler"] || p.Scheduler)
		if !seen["mailpit"] {
			p.Mailpit = p.Environment == "development" || p.Environment == "staging"
		}
	}
	if php != "" {
		if p.Kind != "Laravel PHP" || !regexp.MustCompile(`^8\.[0-9]$`).MatchString(php) || d.fixedPHP && p.PHP != php {
			return d, errors.New("Check PHP selection against harbor.yaml")
		}
		p.PHP = php
		d.fixedPHP = true
	}
	if profile != "" {
		p.Profile = profile
	}
	if p.Profile == "" && p.Kind == "Laravel PHP" && read("provision/supervisor/default.sh") != "" && read("provision/crontab/scheduler.sh") != "" {
		d.Requirements = append(d.Requirements, "Worker and scheduler scripts detected. Review the laravel-production-v1 profile for managed production services.")
	}
	if p.Profile == ProductionProfile {
		p.PublicPreview = !privatePreview
		if p.Environment == "" {
			p.Environment = "production"
		}
		if !seen["workers"] {
			p.Workers = 1
		}
		if !seen["scheduler"] {
			p.Scheduler = true
		}
		if regexp.MustCompile(`health\s*:\s*['"]/up['"]`).MatchString(read("bootstrap/app.php")) {
			p.Health = "/up"
			d.Health = p.Health
		}
		p.WorkerScript = read("provision/supervisor/default.sh") != ""
		p.SchedulerScript = read("provision/crontab/scheduler.sh") != ""
		p.InvoiceBackup = strings.Contains(read("config/filesystems.php"), "INVOICE_BACKUP_PASSWORD")
		if !existsRegular(root, "composer.lock") || !existsRegular(root, "package-lock.json") {
			return d, errors.New("Production requires composer.lock and package-lock.json")
		}
		d.Requirements = append(d.Requirements, "Composer 2", "Node.js >=22.12", "MySQL 8", "Dedicated persistent Redis", "HTTPS preview", "SMTP")
	}
	if err := runtimeRequirements(&d, &p, read); err != nil {
		if err == ErrPackageManagerConflict {
			// Keep only the checkout identity for matching an existing deployment.
			return Detection{Revision: d.Revision, Spec: models.Plan{
				Repo: p.Repo, Branch: p.Branch, Domain: p.Domain, Root: p.Root,
			}}, err
		}
		return Detection{}, err
	}
	if !d.fixedPHP && p.Kind == "Laravel PHP" {
		for os, php := range map[string]string{"Ubuntu 24.04": "8.3", "Ubuntu 22.04": "8.1", "Debian GNU/Linux 12": "8.2", "Debian GNU/Linux 13": "8.4"} {
			if strings.HasPrefix(s.OS, os) {
				for _, r := range d.Requirements {
					if (strings.HasPrefix(r, "PHP ^8.") || strings.HasPrefix(r, "PHP >=8.")) && php >= p.PHP {
						p.PHP = php
					}
				}
				if !strings.Contains(read("composer.json"), `"php"`) {
					p.PHP = php
				}
			}
		}
	}
	if p.Profile != "" {
		for _, ext := range []string{"gd", "dom", "redis", "zip", "mbstring", "pdo_mysql", "pcntl"} {
			if !slices.Contains(d.Requirements, "ext-"+ext) {
				d.Requirements = append(d.Requirements, "ext-"+ext)
			}
		}
	}
	if !validRuntime(p) {
		return Detection{}, invalid
	}
	d.Spec = p
	return d, nil
}

func existsRegular(root *os.Root, name string) bool {
	info, err := root.Lstat(name)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}
