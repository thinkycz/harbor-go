package services

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestPatchPreservesInstalledCoverage(t *testing.T) {
	c := MonitorConfig{Mode: "local", Routes: map[string]int{}, Services: []string{"cron.service"}, Workers: []string{"a", "b", "c"}, Schedulers: map[string]string{"app": "/var/lib/app/marker", "site": "/var/lib/site/marker"}, Renewals: []string{"example.org"}, DiskWarning: 80, DiskCritical: 95, MemoryWarning: 90, ObservationEnabled: true}
	for i := range 14 {
		c.Routes[fmt.Sprintf("https://site%d.example.org/", i)] = 200
	}
	c.Routes["https://site0.example.org/"] = 302
	live := MonitorSnapshot{"original", c}
	cfg, err := live.Patch(`{"services":["cron.service","app.service"],"renewals":["new.example.org"]}`)
	if err != nil {
		t.Fatal(err)
	}
	d, err := live.Compare(cfg)
	if err != nil || len(d.Changes) != 2 || len(d.Removed) != 0 || d.Preserved["routes"] != 14 || d.Preserved["schedulers"] != 2 || d.Preserved["workers"] != 3 {
		t.Fatal(d, err)
	}
	for _, bad := range []string{`{"routes":{"https://site0.example.org/":200}}`, `{"schedulers":{"app":"/var/lib/app/other"}}`, `{"mode":"local"}`, `{}`} {
		if _, err := live.Patch(bad); err == nil {
			t.Fatal(bad)
		}
	}
	var stale MonitorConfig
	if err = json.Unmarshal([]byte(cfg), &stale); err != nil {
		t.Fatal(err)
	}
	delete(stale.Routes, "https://site0.example.org/")
	delete(stale.Schedulers, "site")
	stale.Workers = stale.Workers[:2]
	stale.Services = stale.Services[1:]
	stale.Renewals = stale.Renewals[1:]
	raw, _ := json.Marshal(stale)
	if d, e := live.Compare(string(raw)); e != nil || len(d.Removed) != 5 || d.Preserved["routes"] != 13 {
		t.Fatal(d, e)
	}
}

func TestDeploymentMonitorCapacity(t *testing.T) {
	cfg := MonitorConfig{Mode: "local", Routes: map[string]int{}, DiskWarning: 80, DiskCritical: 90, MemoryWarning: 90}
	for i := range 64 {
		cfg.Routes[fmt.Sprintf("https://site%d.example.org/up", i)] = 200
	}
	raw, _ := json.Marshal(cfg)
	if err := ValidateMonitor(raw); err != nil {
		t.Fatal(err)
	}
	cfg.Routes["https://overflow.example.org/up"] = 200
	raw, _ = json.Marshal(cfg)
	if ValidateMonitor(raw) == nil {
		t.Fatal("expected a bounded route count")
	}
}
