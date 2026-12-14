package services

import (
	"app/models"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

type MonitorSnapshot struct {
	Revision      string        `json:"revision"`
	Configuration MonitorConfig `json:"configuration"`
}

const readMonitor = `
import json, hashlib, pathlib
p=pathlib.Path('/etc/harbor/continuity.json')
marker=pathlib.Path('/usr/local/lib/harbor/.local-monitor-v1')
assert not p.is_symlink() and not p.parent.is_symlink()
if not p.exists() and not marker.exists():
 print('{"revision":"absent"}')
else:
 assert marker.is_file() and p.is_file() and p.stat().st_uid==0 and not p.stat().st_mode & 0o022 and p.stat().st_size<=16384
 raw=p.read_bytes()
 c=json.loads(raw)
 assert isinstance(c.get("routes"),dict) and isinstance(c.get("schedulers"),dict)
 assert all(isinstance(c.get(k),list) for k in ("workers","services","renewals"))
 assert c.get("mode")=="local" and set(c)==set("mode routes workers services schedulers renewals diskWarning diskCritical memoryWarning observationEnabled".split())
 print(json.dumps(dict(revision=hashlib.sha256(raw).hexdigest(),configuration=c)))
`

func (a *AdminSession) LiveMonitor(ctx context.Context, s models.Server) (MonitorSnapshot, error) {
	data, err := a.Run(ctx, s, []byte(readMonitor), nil)
	if err != nil {
		return MonitorSnapshot{}, err
	}
	var live MonitorSnapshot
	if json.Unmarshal(data, &live) == nil {
		if live.Revision == "absent" {
			return live, nil
		}
		raw, _ := json.Marshal(live.Configuration)
		if _, err := monitorConfigProgram(raw, true); err == nil && len(live.Revision) == 64 {
			return live, nil
		}
	}
	return MonitorSnapshot{}, errors.New("cannot verify installed monitoring. Check the managed configuration before continuing")
}

type additions struct {
	Routes     map[string]int    `json:"routes"`
	Services   []string          `json:"services"`
	Renewals   []string          `json:"renewals"`
	Workers    []string          `json:"workers"`
	Schedulers map[string]string `json:"schedulers"`
}

func (live MonitorSnapshot) Patch(input string) (string, error) {
	var p additions
	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.DisallowUnknownFields()
	if live.Configuration.Routes == nil || live.Configuration.Schedulers == nil || live.Revision == "absent" || !json.Valid([]byte(input)) || decoder.Decode(&p) != nil || len(p.Routes)+len(p.Schedulers)+len(p.Workers)+len(p.Services)+len(p.Renewals) == 0 {
		return "", errors.New("provide additions to an installed monitor")
	}
	var c MonitorConfig
	raw, _ := json.Marshal(live.Configuration)
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", err
	}
	for k, v := range p.Routes {
		if old, ok := c.Routes[k]; ok && old != v {
			return "", errors.New("route already has a different expectation. Compare a full update")
		}
		c.Routes[k] = v
	}
	for k, v := range p.Schedulers {
		if old, ok := c.Schedulers[k]; ok && old != v {
			return "", errors.New("scheduler already has a different marker")
		}
		c.Schedulers[k] = v
	}
	for list, values := range map[*[]string][]string{&c.Services: p.Services, &c.Renewals: p.Renewals, &c.Workers: p.Workers} {
		for _, v := range values {
			if !slices.Contains(*list, v) {
				*list = append(*list, v)
			}
		}
	}
	raw, _ = json.Marshal(c)
	return string(raw), ValidateMonitor(raw)
}

type MonitorComparison struct {
	Preserved map[string]int `json:"preserved"`
	Changes   []string       `json:"changes"`
	Removed   []string       `json:"removed"`
}

func entries(c MonitorConfig) map[string]string {
	out := map[string]string{}
	if c.Mode == "" {
		return out
	}
	for k, v := range c.Routes {
		out["routes "+k] = fmt.Sprintf("HTTP %d", v)
	}
	for k, v := range c.Schedulers {
		out["schedulers "+k] = v
	}
	for group, list := range map[string][]string{"workers": c.Workers, "services": c.Services, "renewals": c.Renewals} {
		for _, item := range list {
			out[group+" "+item] = ""
		}
	}
	out["disk warning"] = fmt.Sprint(c.DiskWarning)
	out["disk critical"] = fmt.Sprint(c.DiskCritical)
	out["memory warning"] = fmt.Sprint(c.MemoryWarning)
	out["observation"] = fmt.Sprint(c.ObservationEnabled)
	return out
}
func (live MonitorSnapshot) Compare(input string) (MonitorComparison, error) {
	d := MonitorComparison{map[string]int{}, []string{}, []string{}}
	if err := ValidateMonitor([]byte(input)); err != nil {
		return d, err
	}
	var c MonitorConfig
	if err := json.Unmarshal([]byte(input), &c); err != nil {
		return d, err
	}
	before, after := entries(live.Configuration), entries(c)
	for k, v := range before {
		w, ok := after[k]
		if !ok {
			d.Removed = append(d.Removed, strings.TrimSpace(k+" "+v))
		} else if v != w {
			d.Changes = append(d.Changes, k+" "+v+" → "+w)
		} else if group, _, _ := strings.Cut(k, " "); slices.Contains([]string{"routes", "workers", "services", "renewals", "schedulers"}, group) {
			d.Preserved[group]++
		}
	}
	for k, v := range after {
		if _, ok := before[k]; !ok {
			d.Changes = append(d.Changes, strings.TrimSpace("+ "+k+" "+v))
		}
	}
	sort.Strings(d.Removed)
	sort.Strings(d.Changes)
	return d, nil
}
func (d MonitorComparison) Summary() string {
	var lines []string
	for _, k := range []string{"routes", "services", "workers", "renewals", "schedulers"} {
		if n := d.Preserved[k]; n > 0 {
			lines = append(lines, fmt.Sprintf("%d %s preserved", n, k))
		}
	}
	lines = append(lines, d.Changes...)
	for _, k := range d.Removed {
		lines = append(lines, "Remove "+k)
	}
	return strings.Join(lines, "\n")
}
