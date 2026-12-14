package services

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"time"

	"app/models"
	"app/ops"
)

type MonitorConfig struct {
	Mode               string            `json:"mode"`
	Routes             map[string]int    `json:"routes"`
	Workers            []string          `json:"workers"`
	Services           []string          `json:"services"`
	Schedulers         map[string]string `json:"schedulers"`
	Renewals           []string          `json:"renewals"`
	DiskWarning        int               `json:"diskWarning"`
	DiskCritical       int               `json:"diskCritical"`
	MemoryWarning      int               `json:"memoryWarning"`
	ObservationEnabled bool              `json:"observationEnabled"`
}

func monitorBundle(data []byte) (string, error) {
	body, err := monitorProgram(data)
	if err != nil {
		return "", err
	}
	return "cd / && exec sudo -k -- /usr/bin/python3 -IB -c '" + body + "'", nil
}
func monitorProgram(data []byte) (string, error) { return monitorConfigProgram(data, false) }
func (a *AdminSession) ApplyBaseMonitor(ctx context.Context, s models.Server) error {
	body, err := monitorConfigProgram([]byte(`{"mode":"local","routes":{},"services":["nginx.service","cron.service","certbot.timer"],"diskWarning":80,"diskCritical":90,"memoryWarning":90}`), true)
	if err != nil {
		return err
	}
	_, err = a.Run(ctx, s, []byte(body), nil)
	return err
}
func monitorConfigProgram(data []byte, base bool) (string, error) {
	return reviewedMonitorProgram(data, base, "absent")
}
func reviewedMonitorProgram(data []byte, base bool, revision string) (string, error) {
	var cfg MonitorConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if !json.Valid(data) || len(data) > 16384 || dec.Decode(&cfg) != nil || cfg.Mode != "local" || !base && len(cfg.Routes) == 0 || len(cfg.Routes) > 16 || cfg.DiskWarning <= 0 || cfg.DiskWarning >= cfg.DiskCritical || cfg.DiskCritical > 100 || cfg.MemoryWarning < 1 || cfg.MemoryWarning > 100 {
		return "", errors.New("invalid local monitor configuration")
	}
	name := regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,251}$`)
	for raw, expected := range cfg.Routes {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || !name.MatchString(u.Host) || u.User != nil || u.RawQuery != "" || u.Fragment != "" || expected < 200 || expected >= 400 {
			return "", errors.New("use HTTPS routes without credentials or queries and expected 2xx or 3xx statuses")
		}
	}
	for _, domain := range cfg.Renewals {
		if !name.MatchString(domain) {
			return "", errors.New("invalid renewal name")
		}
	}
	worker := regexp.MustCompile(`^[a-zA-Z0-9_.:-]+$`)
	for _, w := range cfg.Workers {
		if !worker.MatchString(w) {
			return "", errors.New("invalid worker")
		}
	}
	unit := regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]*[.](service|timer)$`)
	for _, v := range cfg.Services {
		if !unit.MatchString(v) {
			return "", errors.New("invalid unit")
		}
	}
	marker := regexp.MustCompile(`^/(var/lib/[a-zA-Z0-9_-]+|home/[a-z0-9_-]+/[.]forge)/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)
	for key, path := range cfg.Schedulers {
		if !name.MatchString(key) || !marker.MatchString(path) {
			return "", errors.New("invalid scheduler marker")
		}
	}
	if cfg.ObservationEnabled && (len(cfg.Services) == 0 || len(cfg.Renewals) == 0) {
		return "", errors.New("confirm services and independent certificate checks first")
	}
	if cfg.Workers == nil {
		cfg.Workers = []string{}
	}
	if cfg.Services == nil {
		cfg.Services = []string{}
	}
	if cfg.Schedulers == nil {
		cfg.Schedulers = map[string]string{}
	}
	if cfg.Renewals == nil {
		cfg.Renewals = []string{}
	}
	bundle := map[string]any{"config": cfg, "expected": revision}
	for _, key := range []string{"control.py", "continuity.py", "harbor-monitor.service", "harbor-monitor.timer"} {
		b, err := ops.Assets.ReadFile(key)
		if err != nil {
			return "", err
		}
		bundle[key] = string(b)
	}
	raw, err := json.Marshal(bundle)
	if err != nil {
		return "", err
	}
	setup, err := ops.Assets.ReadFile("install.py")
	if err != nil {
		return "", err
	}
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	writer.Write(setup)
	writer.Write([]byte("\ninstall(json.loads(__import__('base64').b64decode('" + base64.StdEncoding.EncodeToString(raw) + "')))\n"))
	if err := writer.Close(); err != nil {
		return "", err
	}
	return `import gzip,base64;exec(gzip.decompress(base64.b64decode("` + base64.StdEncoding.EncodeToString(compressed.Bytes()) + `")))`, nil
}

func ValidateMonitor(data []byte) error {
	_, err := monitorBundle(data)
	return err
}

func InstallMonitor(ctx context.Context, c Connection, data []byte, apply bool) error {
	command, err := monitorBundle(data)
	if err != nil || !apply {
		return err
	}
	return interactive(ctx, c, 7*time.Minute, command, nil)
}

func Control(ctx context.Context, c Connection, action string) error {
	switch action {
	case "nginx-test", "nginx-reload", "monitor", "renewal-check":
	default:
		return errors.New("unknown action")
	}
	return interactive(ctx, c, 5*time.Minute, "cd / && exec sudo -k -- /usr/bin/python3 -IB /usr/local/lib/harbor/control.py "+action, nil)
}

func adminProgram(kind string, p models.Project) ([]byte, error) {
	data, err := ops.Assets.ReadFile("admin.py")
	if err != nil {
		return nil, err
	}
	if kind == "ubuntu-security" || kind == "ubuntu-patches" {
		archive, err := ops.Assets.ReadFile(strings.ReplaceAll(kind, "-", "_") + ".py")
		if err != nil {
			return nil, err
		}
		data = append(data, '\n')
		data = append(data, archive...)
	}
	if kind == "forge-review" || kind == "forge-retire" {
		retirement, err := ops.Assets.ReadFile("forge_retirement.py")
		if err != nil {
			return nil, err
		}
		data = append(data, '\n')
		data = append(data, retirement...)
	}
	args, err := json.Marshal([]string{kind, p.Owner, p.Domain, p.Root, p.Settings.V["php"]})
	if err != nil {
		return nil, err
	}
	data = append(data, []byte("\nadmin(*"+string(args)+")\n")...)
	return data, nil
}
func (a *AdminSession) Task(ctx context.Context, s models.Server, kind string, p models.Project, prompt Prompt) error {
	data, err := adminProgram(kind, p)
	if err != nil {
		return err
	}
	_, err = a.Run(ctx, s, data, prompt)
	return err
}
func AdminTask(ctx context.Context, c Connection, kind string, p models.Project) error {
	data, err := adminProgram(kind, p)
	if err != nil {
		return err
	}
	return interactive(ctx, c, 20*time.Minute, `cd / && exec sudo -k -- /usr/bin/python3 -IB -c 'import base64;exec(base64.b64decode("`+base64.StdEncoding.EncodeToString(data)+`"))'`, nil)
}

func (a *AdminSession) ApplyMonitor(ctx context.Context, s models.Server, data []byte, revision string) error {
	body, err := reviewedMonitorProgram(data, false, revision)
	if err != nil {
		return err
	}
	_, err = a.Run(ctx, s, []byte(body), nil)
	return err
}
