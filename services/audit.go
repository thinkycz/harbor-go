package services

import (
	"app/models"
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"time"
)

//go:embed audit.py
var auditProgram string

const auditPrefix = "HARBOR_AUDIT_V1 "

type auditOutput struct {
	terminal io.Writer
	data     bytes.Buffer
	capture  bool
	start    bool
}

func (a *auditOutput) Write(p []byte) (int, error) {
	// Pass prompts through immediately. Only capture the final machine-readable line.
	for _, b := range p {
		if a.capture {
			if b == '\n' {
				a.capture = false
				a.start = true
				continue
			}
			if a.data.Len() > 65536 {
				return 0, errors.New("oversized audit")
			}
			a.data.WriteByte(b)
			continue
		}
		if a.start && b == 0x1e {
			a.capture = true
			continue
		}
		a.start = b == '\n'
		if _, err := a.terminal.Write([]byte{b}); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (a *auditOutput) checks() ([]models.Resource, error) {
	var entries []struct {
		Name   string `json:"name"`
		Detail string `json:"detail"`
	}
	payload, ok := bytes.CutPrefix(bytes.TrimSpace(a.data.Bytes()), []byte(auditPrefix))
	data, err := base64.StdEncoding.DecodeString(string(payload))
	if !ok || err != nil || json.Unmarshal(data, &entries) != nil || len(entries) == 0 {
		return nil, errors.New("missing or invalid audit report")
	}
	label := regexp.MustCompile(`^(Root crontab|Composer update|Package cleanup|Root MySQL catalog|MySQL accounts|MySQL schema grants|Non-transactional application tables|Nginx configuration|Renewal letsencrypt-renew-(domain-)?[0-9]+|(nginx|redis-server|php8[.]4-fpm|supervisor|cron)[.]service|(certbot|harbor-monitor)[.]timer)$`)
	value := regexp.MustCompile(`^([0-9]+( matching entries| entries)?|active|inactive or unavailable|valid|check failed|Check failed|unavailable|Empty|Unsafe schedule ownership|Review schedule|Untrusted script location|Missing or unsafe renewal script|Forge endpoint|Review authority)$`)
	rows := make([]models.Resource, 0, len(entries))
	for _, entry := range entries {
		if !label.MatchString(entry.Name) || !value.MatchString(entry.Detail) {
			return nil, errors.New("unexpected audit field")
		}
		rows = append(rows, models.Resource{"name": entry.Name, "detail": entry.Detail})
	}
	return rows, nil
}

func AdminAudit(ctx context.Context, c Connection) ([]models.Resource, error) {
	payload := base64.StdEncoding.EncodeToString([]byte(auditProgram))
	output := &auditOutput{}
	err := interactive(ctx, c, 4*time.Minute, `cd / && exec sudo -k -- /usr/bin/python3 -IB -c 'import base64;exec(base64.b64decode("`+payload+`"))'`, output)
	if err != nil {
		return nil, err
	}
	return output.checks()
}

func ContinuityJob(ctx context.Context, c Connection, job, snapshot string) error {
	unit, err := continuityUnit(job, snapshot)
	if err != nil {
		return err
	}
	return interactive(ctx, c, 5*time.Hour, "cd / && exec sudo -k -- /usr/bin/systemctl start "+unit, nil)
}

func continuityUnit(job, snapshot string) (string, error) {
	switch job {
	case "backup", "monitor":
		if snapshot == "" {
			return "harbor-" + job + ".service", nil
		}
	case "verify":
		if regexp.MustCompile("^[0-9a-f]{64}$").MatchString(snapshot) {
			return "harbor-verify@" + snapshot + ".service", nil
		}
	}
	return "", errors.New("choose backup, monitor, or verify with a full lowercase snapshot ID")
}

func interactive(ctx context.Context, c Connection, timeout time.Duration, command string, output *auditOutput) error {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return errors.New("run this command from an interactive terminal")
	}
	defer tty.Close()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args, err := sshOptions(ctx, c, os.Getenv("HARBOR_SSH_CONFIG"))
	if err != nil {
		return err
	}
	// Only the remote sudo process reads the password on its own terminal.
	args[0] = "-tt"
	cmd := exec.CommandContext(ctx, "ssh", append(args, "--", c.Host, command)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	if output != nil {
		output.terminal = tty
		cmd.Stdout = output
	}
	return cmd.Run()
}

func (a *AdminSession) Audit(ctx context.Context, s models.Server) ([]models.Resource, error) {
	data, err := a.Run(ctx, s, []byte(auditProgram), nil)
	if err != nil {
		return nil, err
	}
	out := &auditOutput{terminal: io.Discard, start: true}
	if _, err := out.Write(data); err != nil {
		return nil, err
	}
	return out.checks()
}
