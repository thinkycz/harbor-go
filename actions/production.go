package actions

import (
	"app/models"
	"app/services"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/model"
)

//go:embed remote/production.py
var productionScript string

//go:embed remote/launch.py
var launchReview string

var launchScript = launchReview + `
try:
    print(json.dumps(review_production(args)))
except Exception:
    print("{}")
`

func productionBuild(p models.Plan) string {
	checks := ""
	if p.WorkerScript {
		checks += "test -f provision/supervisor/default.sh\n"
	}
	if p.SchedulerScript {
		checks += "test -f provision/crontab/scheduler.sh\n"
	}
	return checks + `test -s composer.lock && test -s package-lock.json || exit 1
test -L storage && test -w storage && test -w bootstrap/cache || exit 1
php "$(command -v composer)" install --no-dev --no-interaction --prefer-dist --optimize-autoloader
php "$(command -v composer)" check-platform-reqs --no-dev
npm ci --include=dev --install-links
npm run build
test -s public/build/manifest.json
php artisan config:clear
(umask 077; php artisan optimize)
chmod 600 bootstrap/cache/config.php
php -r '
require "vendor/autoload.php";
$app = require "bootstrap/app.php";
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
$c = $app["config"];
if ($c["app.env"] !== "production" || $c["app.debug"] || $c["queue.default"] !== "redis" || (int)$c["queue.connections.redis.retry_after"] <= 300) exit(1);
$db = $app["db"]->connection();
$row = $db->getPdo()->query("SELECT DATABASE(),CURRENT_USER()")->fetch(PDO::FETCH_NUM);
if ($db->getDriverName() !== "mysql" || $row[0] !== $argv[1] || explode("@",$row[1])[0] !== $argv[1]) exit(1);
if (!$app["redis"]->connection()->ping()) exit(1);
' ` + p.Owner + `
php artisan storage:link --force`
}

func previewSecret(ctx context.Context, draft models.Provision, purpose string) (string, error) {
	spec := draft.Spec.V
	scope := fmt.Sprintf("%s · %d · %s · %s", spec.Domain, draft.ServerID, draft.Token, purpose)
	value, err := services.Dialog(ctx, scope, "", "siteSecret")
	if err != nil {
		return "", err
	}
	defer clear(value)
	if !regexp.MustCompile("^[0-9a-f]{64}$").Match(value) {
		return "", errors.New("Invalid saved site credential")
	}
	return string(value), nil
}

func configurationKeys(invoice bool) []string {
	keys := []string{"APP_NAME", "MAIL_HOST", "MAIL_PORT", "MAIL_USERNAME", "MAIL_PASSWORD", "MAIL_FROM_ADDRESS", "MAIL_FROM_NAME"}
	if invoice {
		keys = append(keys, "INVOICE_BACKUP_PASSWORD", "INVOICE_BACKUP_MIRROR")
	}
	return keys
}

func ConfigurationGroup(group string, invoice bool) ([]string, error) {
	switch group {
	case "":
		return configurationKeys(invoice), nil
	case "mail":
		return []string{"MAIL_HOST", "MAIL_PORT", "MAIL_USERNAME", "MAIL_PASSWORD"}, nil
	case "identity":
		return []string{"APP_NAME", "MAIL_FROM_ADDRESS", "MAIL_FROM_NAME"}, nil
	case "mirror":
		if invoice {
			return []string{"INVOICE_BACKUP_MIRROR"}, nil
		}
	}
	return nil, errors.New("Unsupported configuration group for this site")
}

func privateValues(ctx context.Context, domain string, keys []string) (map[string]string, error) {
	values := map[string]string{}
	for _, key := range keys {
		kind := "input"
		hint := "Enter " + key + " privately on this Mac."
		if strings.HasSuffix(key, "PASSWORD") {
			kind = "secret"
		}
		if key == "INVOICE_BACKUP_PASSWORD" {
			hint = "Use the independently saved encryption password, at least 32 characters. Keep it available for older archives."
		}
		if key == "INVOICE_BACKUP_MIRROR" {
			hint = "Absolute directory on the private off-site mount containing .easyinvoice-backup-volume."
		}
		b, err := services.Dialog(ctx, domain+" · "+key, hint, kind)
		if err != nil {
			return nil, err
		}
		v := string(b)
		clear(b)
		port, _ := strconv.Atoi(v)
		if v == "" || len(v) > 1024 || strings.ContainsAny(v, "\x00\r\n") || key == "MAIL_PORT" && (port < 1 || port > 65535) || key == "INVOICE_BACKUP_PASSWORD" && len([]rune(v)) < 32 || key == "INVOICE_BACKUP_MIRROR" && !strings.HasPrefix(v, "/") {
			return nil, fmt.Errorf("Check %s", key)
		}
		values[key] = v
	}
	return values, nil
}

type ProductionStatus struct {
	PublicPreview   bool     `json:"publicPreview"`
	CapturedMail    bool     `json:"capturedMail"`
	PreviewVerified bool     `json:"previewVerified"`
	Access          string   `json:"access"`
	Revision        string   `json:"revision"`
	Configured      []string `json:"configured"`
	Required        []string `json:"required"`
	Blockers        []string `json:"blockers"`
	Checks          []string `json:"ownerChecks"`
	Attested        bool     `json:"attested"`
	Next            string   `json:"nextAction"`
}

func ProductionReview(p models.Project, action string, status ProductionStatus) (string, error) {
	summary := p.Domain + " · " + status.Revision + "\n"
	switch action {
	case "configure":
		if status.Access != "private" {
			return "", errors.New("Restrict access before replacing production configuration")
		}
		return summary + "Replace private settings in native dialogs, rebuild cached configuration and restart workers. Keys: " + strings.Join(status.Required, ", "), nil
	case "restrict":
		return summary + "Require the original preview password for HTTPS access.", nil
	case "open_preview":
		if status.Access != "private" || !status.PreviewVerified || !status.CapturedMail || !shaPattern.MatchString(status.Revision) {
			return "", errors.New("Verify private preview health and mail capture first")
		}
		return summary + "Remove the Harbor password. Anyone can access this preview, including registration. Mail stays in Mailpit. Production checks remain outstanding.\n" + strings.Join(status.Blockers, "\n"), nil
	case "launch":
		if status.Access != "private" || !shaPattern.MatchString(status.Revision) || len(status.Checks) == 0 || len(status.Blockers) > 0 {
			return "", errors.New("Resolve production checks before opening traffic")
		}
		return summary + "Open public traffic. Approve only after personally confirming every check:\n• " + strings.Join(status.Checks, "\n• "), nil
	}
	return "", errors.New("Unsupported production action")
}

func Production(ctx context.Context, s models.Server, p models.Project, action, expected string) (ProductionStatus, error) {
	return ProductionWithGroup(ctx, s, p, action, expected, "")
}

func ProductionWithGroup(ctx context.Context, s models.Server, p models.Project, action, expected, group string) (ProductionStatus, error) {
	var out ProductionStatus
	if p.ServerID != s.ID || p.Settings.V["profile"] != ProductionProfile || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(p.Settings.V["provision"]) {
		return out, errors.New("Select a Harbor production profile")
	}
	if services.From(ctx).Administrator.Status(s) != "unlocked" {
		return out, services.ErrLocked
	}
	if busy, e := Busy(ctx, p.ID); e != nil || busy {
		return out, ErrBusy
	}
	d, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").First(ctx)
	if err != nil {
		return out, err
	}
	invoice := p.Settings.V["invoiceBackup"] == "yes"
	payload := map[string]any{"token": p.Settings.V["provision"], "root": p.Root, "owner": p.Owner, "domain": p.Domain, "current": p.Settings.V["current"], "revision": d.Revision, "action": action, "keys": configurationKeys(invoice)}
	opening := action == "launch" || action == "open_preview"
	if action != "status" {
		if !slices.Contains([]string{"launch", "open_preview", "restrict", "configure"}, action) {
			return out, errors.New("Unsupported production action")
		}
		if opening && (expected != d.Revision || d.Status != "success") || action == "configure" && expected != "" && expected != d.Revision {
			return out, errors.New("Release changed. Review production readiness again")
		}
		if opening && VerifyRoute(ctx, p, nil)["status"] != "401" {
			return out, errors.New("Private HTTPS access changed. Check production readiness again")
		}
		if action == "configure" {
			keys, e := ConfigurationGroup(group, invoice)
			if e != nil {
				return out, e
			}
			payload["group"] = group
			values, e := privateValues(ctx, p.Domain, keys)
			if e != nil {
				return out, e
			}
			payload["values"] = values
		}
	}
	run := func(ctx context.Context) error {
		out = ProductionStatus{}
		return privilegedWithin(ctx, s, productionScript+"\n"+launchScript, payload, &out, 3*time.Minute)
	}
	if err = run(ctx); err != nil {
		return out, err
	}
	if out.Access != "private" && out.Access != "public" {
		return out, errors.New("Cannot confirm production state. Check the website mapping and Activity before retrying")
	}
	if d.Status != "success" || out.Revision != d.Revision {
		out.PreviewVerified = false
		out.Blockers = append(out.Blockers, "Verify the latest successful deployment and active revision.")
	}
	route := VerifyRoute(ctx, p, nil)
	if out.Access == "private" && route["status"] != "401" || out.Access == "public" && route["state"] != "Healthy" {
		out.PreviewVerified = false
		if opening && out.Access == "public" {
			payload["action"] = "restrict"
			recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			if run(recovery) != nil || out.Access != "private" {
				return ProductionStatus{}, errors.New("Public check failed. Preview protection unconfirmed. Inspect nginx immediately")
			}
			out.PreviewVerified = false
		}
		out.Blockers = append(out.Blockers, "Check the external HTTPS response and DNS.")
	}
	out.Required = configurationKeys(invoice)
	out.Checks = []string{"Registration, verification email and queued delivery tested", "Independent recovery keys saved and off-site restore rehearsed", "Operator details and privacy disclosures reviewed"}
	if invoice {
		out.Checks = append(out.Checks, "Guest invoice, PDF download and isolation in a second browser tested", "Account backup replicated and restored in isolation")
	}
	out.Next = "Review the private preview and confirm the owner checks before opening traffic."
	if out.Access == "public" {
		out.Next = "Verify the public route and active revision in the latest inventory."
	}
	if len(out.Blockers) > 0 {
		out.Next = "Resolve the blockers and check readiness again."
	}
	if out.PublicPreview && out.PreviewVerified {
		out.Next = "Public preview verified. Restore private access before configuring production."
		if out.CapturedMail {
			out.Next += " Mail stays in Mailpit."
		}
	} else if out.PreviewVerified && len(out.Blockers) > 0 {
		out.Next = "Private preview verified. Keep access restricted until the public launch checks pass."
	}
	return out, nil
}
