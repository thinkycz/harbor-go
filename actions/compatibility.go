package actions

import (
	"app/models"
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Requirement struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	State   string `json:"state"`
	Install string `json:"install,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

var versionNumber = regexp.MustCompile(`^(?:[0-9]+:)?v?([0-9]+(?:\.[0-9]+){0,2})`)

func satisfies(raw, constraint string) bool {
	if constraint == "" {
		return true
	}
	parts := versionNumber.FindStringSubmatch(raw)
	if parts == nil {
		return false
	}
	version, err := semver.NewVersion(parts[1])
	if err != nil {
		return false
	}
	bounds, err := semver.NewConstraint(strings.ReplaceAll(strings.ReplaceAll(constraint, "||", "|"), "|", "||"))
	return err == nil && bounds.Check(version)
}

func DetectCompatible(ctx context.Context, dir string, s models.Server, domain, environment string) (Detection, error) {
	return DetectSelected(ctx, dir, s, domain, environment, "", "")
}

// DetectDefaults applies starter settings only to a new checkout. Saved sites
// and manual edits use DetectSelected with their own choices.
func DetectDefaults(ctx context.Context, dir string, s models.Server, domain string) (Detection, error) {
	d, err := detectSite(dir, s, domain, "", "", "")
	if err != nil {
		return d, err
	}
	if d.previewEligible && d.Spec.Profile == "" {
		d, err = detectSite(dir, s, domain, "production", "", ProductionProfile)
		if err != nil {
			return d, err
		}
	}
	if d.Spec.Profile == ProductionProfile && d.appName != "" {
		d.Spec.Name = d.appName
	}
	if d.Spec.Profile == ProductionProfile && !d.explicitMailpit {
		d.Spec.Mailpit = true
		for i, r := range d.Requirements {
			if r == "SMTP" {
				d.Requirements[i] = "Private Mailpit capture"
			}
		}
	}
	return resolveSoftware(ctx, s, d)
}

func DetectSelected(ctx context.Context, dir string, s models.Server, domain, environment, php, profile string) (Detection, error) {
	d, e := detectSite(dir, s, domain, environment, php, profile)
	if e != nil {
		return d, e
	}
	return resolveSoftware(ctx, s, d)
}

func resolveSoftware(ctx context.Context, s models.Server, d Detection) (Detection, error) {
	observation, e := model.Query[models.Observation]().WhereEq("server_id", s.ID).WhereEq("kind", "runtimes").First(ctx)
	if e != nil && !db.IsNotFound(e) {
		return d, e
	}
	d.resolve(observation)
	return d, nil
}

func (d *Detection) resolve(o models.Observation) {
	d.Compatibility = nil
	if o.CheckedAt == nil || o.CheckedAt.After(time.Now()) || time.Since(*o.CheckedAt) > 15*time.Minute || o.Issue != "" {
		d.Compatibility = []Requirement{{Name: "Inventory", State: "unverified", Reason: "Refresh the server inventory to check software versions."}}
		return
	}
	p := &d.Spec
	installed := map[string]models.Resource{}
	var php []string
	for _, item := range o.Items.V {
		if item["history"] != "" {
			continue
		}
		name := item["name"]
		installed[name] = item
		if regexp.MustCompile(`^php8\.[0-9]$`).MatchString(name) {
			php = append(php, name)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(php)))
	add := func(name, version, state, install, reason string) {
		d.Compatibility = append(d.Compatibility, Requirement{name, version, state, install, reason})
	}
	check := func(name, software, constraint string) {
		x := installed[name]
		if x["state"] == "Installed" {
			if !satisfies(x["version"], constraint) {
				add(name, x["version"], "blocked", "", "Requires "+constraint+". Review the existing runtime before changing it.")
				return
			}
			if x["service"] != "" && x["service"] != "active" {
				add(name, x["version"], "blocked", "", "Check the "+name+" service in Software.")
				return
			}
			add(name, x["version"], "installed", "", "")
		} else if software == "" || constraint != "" && !satisfies(x["available"], constraint) {
			add(name, "", "blocked", "", "No compatible package found. Check the server repositories and required version "+constraint+".")
		} else {
			add(name, x["available"], "missing", software, "")
		}
	}
	check("nginx", "", "")
	if p.TLS {
		check("certbot", "", "")
	}
	if p.Kind == "Laravel PHP" {
		selected := ""
		for _, state := range []string{"Ready", "Installed", "Missing"} {
			for _, name := range php {
				if d.fixedPHP && name != "php"+p.PHP {
					continue
				}
				x := installed[name]
				v := x["version"]
				if state == "Missing" {
					v = x["available"]
				}
				ready := x["state"] == "Installed" && x["fpm"] == "yes" && (x["service"] == "active" || x["service"] == "")
				if (x["state"] == state || state == "Ready" && ready) && satisfies(v, d.phpConstraint) {
					selected = name
					break
				}
			}
			if selected != "" {
				break
			}
		}
		if selected == "" {
			add("PHP "+p.PHP, "", "blocked", "", "No compatible PHP-FPM package for "+d.phpConstraint+". Review the selected PHP version and distribution packages.")
		} else {
			p.PHP = selected[3:]
			x := installed[selected]
			if x["state"] == "Installed" && x["service"] == "inactive" && x["unit"] != "not-found" {
				add(selected, x["version"], "missing", "start-"+selected+"-fpm", "Review starting the inactive PHP-FPM service.")
			} else if x["state"] == "Installed" && x["unit"] != "not-found" && (x["service"] != "" && x["service"] != "active" || x["service"] == "active" && x["fpm"] != "yes") {
				add(selected, x["version"], "blocked", "", "Check the PHP-FPM service and its socket.")
			} else if x["state"] != "Installed" || x["fpm"] != "yes" {
				add(selected, x["available"], "missing", selected, "Includes PHP-FPM and Composer.")
			} else {
				add(selected, x["version"], "installed", "", "")
			}
			modules := "," + x["extensions"] + ","
			for _, req := range d.Requirements {
				ext, found := strings.CutPrefix(req, "ext-")
				if !found {
					continue
				}
				if p.Profile != "" && x["state"] == "Installed" && x["modulesChecked"] != "yes" {
					add(req, "", "unverified", "", "Refresh inventory to inspect CLI and FPM extensions.")
					continue
				}
				if strings.Contains(modules, ","+ext+",") && (ext == "pcntl" || x["modulesChecked"] != "yes" || strings.Contains(","+x["fpmExtensions"]+",", ","+ext+",")) {
					continue
				}
				if p.Profile != "" {
					pkg := map[string]string{"pdo_mysql": "mysql", "dom": "xml", "mbstring": "mbstring", "zip": "zip"}[ext]
					if pkg != "" || ext == "pcntl" {
						if x["state"] == "Installed" {
							if ext == "pcntl" {
								add(req, "", "blocked", "", "Enable PCNTL on the selected CLI.")
							} else {
								add(req, "", "missing", selected+"-"+pkg, "Check CLI and FPM modules.")
							}
						}
						continue
					}
				}
				switch ext {
				case "gd", "redis", "pgsql", "soap", "gmp", "ldap", "imagick":
					add(req, "", "missing", selected+"-"+ext, "")
				case "core", "date", "filter", "hash", "json", "openssl", "pcre", "random", "reflection", "session", "spl", "standard", "zlib", "libxml", "ctype", "iconv", "tokenizer", "fileinfo", "curl", "mbstring", "dom", "xml", "pdo", "zip", "intl", "bcmath", "simplexml", "xmlwriter", "xmlreader", "pdo_mysql", "pdo_sqlite", "sodium", "exif", "posix", "pcntl", "phar", "ftp", "sockets":
				default:
					add(req, "", "unverified", "", "Check this extension with Composer on the selected PHP runtime.")
				}
			}
		}
		if installed["composer"]["state"] == "Installed" || installed[selected]["fpm"] == "yes" {
			constraint := ""
			if p.Profile != "" {
				constraint = "^2.0"
			}
			check("composer", "composer", constraint)
		}
		if p.Database {
			constraint := ""
			if p.Profile != "" {
				constraint = "^8.0"
				if installed["redis-server"]["state"] != "Installed" {
					add("redis-server", "", "missing", "redis", "Required for the dedicated instance.")
				}
			}
			check("mysql", "mysql", constraint)
		}
	}
	if strings.HasPrefix(p.Kind, "Laravel Go") {
		goTool := installed["go"]
		if p.Kind == "Laravel Go" && goTool["state"] == "Installed" && !strings.HasPrefix(goTool["path"], "/opt/go") && satisfies(goTool["version"], d.goConstraint) {
			check("go", "go", d.goConstraint)
		} else if satisfies("1.27.5", d.goConstraint) {
			p.GoVersion = "1.27.5"
			check("go-1.27.5", "go-1.27.5", "")
		} else {
			add("Go", "", "blocked", "", "No supported Go toolchain satisfies "+d.goConstraint+".")
		}
	}
	if p.Kind == "Laravel Go + PostgreSQL" {
		check("psql", "postgresql", "")
	}
	if p.Node != "" || p.PackageManager != "" || p.Kind == "Next.js" {
		selected := ""
		// npm is part of each verified Node archive. A new Node selection must satisfy both pins.
		bundledNPM := map[string]string{"24.24.0": "11.21.3", "22.24.0": "10.9.9"}
		matches := func(version, npm string) bool {
			return (p.Profile == "" || satisfies(version, ">=22.12.0")) && satisfies(version, d.nodeConstraint) && satisfies(version, d.nodeEngines) && satisfies(version, p.Node) && (p.PackageManager != "npm" || satisfies(npm, d.managerConstraint))
		}
		for _, key := range []string{"node", "node-24", "node-22"} {
			x := installed[key]
			if key == "node" && p.Node != "" && installed["node-"+p.Node]["state"] == "Installed" {
				continue
			}
			npm := bundledNPM[x["version"]]
			if key == "node" {
				npm = installed["npm"]["version"]
			}
			if x["state"] == "Installed" && matches(x["version"], npm) {
				selected = key
				if key != "node" {
					p.Node = strings.TrimPrefix(key, "node-")
				}
				add(key, x["version"], "installed", "", "")
				break
			}
		}
		if selected == "" {
			for _, v := range []string{"24.24.0", "22.24.0"} {
				if matches(v, bundledNPM[v]) && installed["node-"+v[:2]]["state"] != "Installed" {
					p.Node = v[:2]
					selected = "node-" + p.Node
					add(selected, v, "missing", selected, "Includes npm "+bundledNPM[v]+".")
					break
				}
			}
			if selected == "" {
				reason := "No supported Node.js version matches the version files and engines constraint."
				if p.PackageManager == "npm" && d.managerConstraint != "" {
					reason += " Check the npm pin " + d.managerConstraint + " against the bundled versions."
				}
				add("Node.js "+p.Node, "", "blocked", "", reason)
			}
		}
		pm := p.PackageManager
		if p.ModernYarn {
			pm = "yarn-modern"
		}
		if pm == "npm" && selected == "node" {
			check("npm", "node", d.managerConstraint)
		}
		if pm != "" && pm != "npm" {
			supported := map[string]string{"pnpm": "10.34.10", "yarn": "1.22.22", "yarn-modern": "4.19.0"}
			if installed[pm]["state"] == "Installed" {
				check(pm, pm, d.managerConstraint)
			} else if satisfies(supported[pm], d.managerConstraint) {
				add(pm, supported[pm], "missing", pm, "")
			} else {
				add(pm, "", "blocked", "", "The supported build is "+supported[pm]+". Check packageManager "+d.managerConstraint+".")
			}
		}
	}
}

func (d Detection) CompatibilityStatus() string {
	status := "ready"
	for _, item := range d.Compatibility {
		switch item.State {
		case "blocked":
			return "blocked"
		case "missing":
			status = "requires_configuration"
		case "unverified":
			if status == "ready" {
				status = "verification_required"
			}
		}
	}
	return status
}
