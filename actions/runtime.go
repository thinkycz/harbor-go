package actions

import (
	"app/models"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
)

var ErrPackageManagerConflict = errors.New("Conflicting package manager and lockfiles")

var major = regexp.MustCompile(`^v?([1-9][0-9])(?:\.[0-9]+){0,2}$`)
var managerName = regexp.MustCompile(`^(npm|pnpm|yarn)(?:@([0-9]+)\.[0-9]+\.[0-9]+(?:\+sha[0-9]+\.[a-f0-9]+)?)?$`)
var extensionName = regexp.MustCompile(`^ext-[a-z0-9_]{1,32}$`)
var envKey = regexp.MustCompile(`^[A-Z][A-Z_0-9]{0,80}$`)
var versionConstraint = regexp.MustCompile(`^[0-9vXx.*~^<>=| ,+-]{1,80}$`)

func runtimeRequirements(d *Detection, p *models.Plan, read func(string) string) error {
	var pkg struct {
		PackageManager string
		Engines        map[string]string
	}
	if raw := read("package.json"); raw != "" {
		if json.Unmarshal([]byte(raw), &pkg) != nil {
			return errors.New("Invalid package.json")
		}
		pm := ""
		if pkg.PackageManager != "" {
			m := managerName.FindStringSubmatch(pkg.PackageManager)
			if m == nil {
				return errors.New("Unsupported packageManager declaration")
			}
			pm = m[1]
			if m[2] != "" {
				d.managerConstraint = strings.Split(strings.TrimPrefix(pkg.PackageManager, pm+"@"), "+")[0]
			}
			if pm == "yarn" && m[2] != "" && m[2] != "1" {
				p.ModernYarn = true
			}
		}
		for _, pair := range [][2]string{{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"package-lock.json", "npm"}, {"npm-shrinkwrap.json", "npm"}} {
			if raw := read(pair[0]); raw != "" {
				if pm != "" && pm != pair[1] {
					return ErrPackageManagerConflict
				}
				pm = pair[1]
				if pm == "yarn" && strings.Contains(raw, "__metadata:") {
					p.ModernYarn = true
				}
			}
		}
		if pm == "" {
			pm = "npm"
		}
		p.PackageManager = pm
		d.Requirements = append(d.Requirements, pm)
	}
	for _, file := range []string{".nvmrc", ".node-version"} {
		if v := strings.TrimSpace(read(file)); v != "" {
			m := major.FindStringSubmatch(v)
			if m == nil || p.Node != "" && p.Node != m[1] {
				return errors.New("Check Node.js version files and manifest")
			}
			p.Node = m[1]
			wanted := strings.TrimPrefix(v, "v")
			if previous := d.nodeConstraint; previous != "" {
				if !strings.HasPrefix(wanted+".", previous+".") && !strings.HasPrefix(previous+".", wanted+".") {
					return errors.New("Conflicting Node.js version files")
				}
				if len(previous) > len(wanted) {
					wanted = previous
				}
			}
			d.nodeConstraint = wanted
		}
	}
	if v := pkg.Engines["node"]; v != "" {
		if !versionConstraint.MatchString(v) {
			return errors.New("Unsupported Node.js engines constraint")
		}
		d.nodeEngines = v
		d.Requirements = append(d.Requirements, "Node.js "+v)
		if m := major.FindStringSubmatch(v); m != nil {
			if p.Node != "" && p.Node != m[1] {
				return errors.New("Conflicting Node.js requirements")
			}
			p.Node = m[1]
		}
	}
	if p.Node != "" {
		d.Requirements = append(d.Requirements, "Node.js "+p.Node)
	}
	if m := regexp.MustCompile(`(?m)^go ([0-9.]+)`).FindStringSubmatch(read("go.mod")); m != nil {
		d.goConstraint = ">=" + m[1]
		d.Requirements = append(d.Requirements, "Go "+m[1])
	}
	if p.Kind != "Laravel PHP" {
		return nil
	}
	var composer struct{ Require map[string]string }
	if json.Unmarshal([]byte(read("composer.json")), &composer) != nil {
		return errors.New("Invalid composer.json")
	}
	var ext []string
	for k, v := range composer.Require {
		if k == "php" {
			if !versionConstraint.MatchString(v) {
				return errors.New("Unsupported PHP constraint")
			}
			d.phpConstraint = v
			d.Requirements = append(d.Requirements, "PHP "+v)
			if m := regexp.MustCompile(`^(?:\^|~|>=)?(8\.[0-9])(?:\.[0-9]+)?$`).FindStringSubmatch(v); m != nil && p.PHP == "" {
				p.PHP = m[1]
			}
		}
		if extensionName.MatchString(k) {
			ext = append(ext, k)
		}
	}
	if p.PHP == "" {
		p.PHP = "8.4"
	}
	if p.Profile == ProductionProfile {
		var lock struct {
			Packages []struct{ Require map[string]string }
		}
		if raw := read("composer.lock"); raw != "" {
			if json.Unmarshal([]byte(raw), &lock) != nil {
				return errors.New("Invalid composer.lock")
			}
			for _, pkg := range lock.Packages {
				for key := range pkg.Require {
					if extensionName.MatchString(key) && !slices.Contains(ext, key) {
						ext = append(ext, key)
					}
				}
			}
		}
	}
	sort.Strings(ext)
	d.Requirements = append(d.Requirements, ext...)
	template := read(".env." + p.Environment + ".example")
	if template == "" {
		template = read(".env.example")
	}
	for _, line := range strings.Split(template, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && envKey.MatchString(k) && strings.Trim(strings.TrimSpace(v), "'\"") == "" && !strings.HasPrefix(k, "DB_") && !strings.HasPrefix(k, "MAIL_") && k != "APP_KEY" && k != "APP_URL" && len(d.MissingKeys) < 100 {
			d.MissingKeys = append(d.MissingKeys, k)
		}
	}
	return nil
}

func validRuntime(p models.Plan) bool {
	if p.Health != "" && (p.Profile == "" || p.Health != "/up") {
		return false
	}
	if p.Profile != "" {
		if p.Profile != ProductionProfile || p.Kind != "Laravel PHP" || p.Environment != "production" || !p.Database || !p.TLS || p.Workers < 1 || !p.Scheduler || p.PackageManager != "npm" || !shaPattern.MatchString(p.Revision) {
			return false
		}
	} else if p.PublicPreview || p.WorkerScript || p.SchedulerScript || p.InvoiceBackup {
		return false
	}
	if p.GoVersion != "" && (p.GoVersion != "1.27.5" || !strings.HasPrefix(p.Kind, "Laravel Go")) {
		return false
	}
	if p.Node != "" && !regexp.MustCompile(`^[1-9][0-9]$`).MatchString(p.Node) || p.ModernYarn && p.PackageManager != "yarn" {
		return false
	}
	switch p.PackageManager {
	case "", "npm", "pnpm", "yarn":
	default:
		return false
	}
	switch p.Environment {
	case "", "production":
		return !p.Meilisearch && (!p.Mailpit || p.Profile == ProductionProfile)
	case "development", "staging":
		return p.Kind == "Laravel PHP" && p.Database
	}
	return false
}
func frontendBuild(p models.Plan) string {
	switch p.PackageManager {
	case "pnpm":
		return "pnpm install --frozen-lockfile\npnpm run build"
	case "yarn":
		if p.ModernYarn {
			return "yarn install --immutable\nyarn run build"
		}
		return "yarn install --frozen-lockfile\nyarn run build"
	}
	return "npm ci\nnpm run build"
}

func ProjectSoftware(p models.Project) []string {
	tools := []string{"nginx"}
	cfg := p.Settings.V
	if p.Kind == "Laravel PHP" {
		tools = append(tools, "composer", "php"+cfg["php"])
	}
	if strings.HasPrefix(p.Kind, "Laravel Go") {
		if cfg["goVersion"] != "" || cfg["interactive"] == "postgres" {
			tools = append(tools, "go-1.27.5")
		} else {
			tools = append(tools, "go")
		}
	}
	if cfg["packageManager"] != "" || cfg["node"] != "" || p.Kind == "Next.js" {
		node := "node"
		if cfg["node"] != "" {
			node += "-" + cfg["node"]
		}
		pm := cfg["packageManager"]
		if pm == "" {
			pm = "npm"
		}
		if cfg["modernYarn"] == "yes" {
			pm = "yarn-modern"
		}
		tools = append(tools, node, pm)
	}
	for _, name := range []string{"mailpit", "meilisearch"} {
		if cfg[name] == "yes" {
			tools = append(tools, name)
		}
	}
	if cfg["profile"] == ProductionProfile {
		tools = append(tools, "redis-server")
	}
	if p.Links.V["mysql:"+p.Owner] != "" {
		tools = append(tools, "mysql")
	}
	if cfg["interactive"] == "postgres" {
		tools = append(tools, "psql")
	}
	return tools
}
