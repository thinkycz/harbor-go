package ops

import (
	"encoding/json"
	"strconv"
	"strings"
)

var EnrollmentScript = Enrollment + "\nrenewal_hook = " + strconv.Quote(RenewalHook) + "\n"

// Keep the installer in its own scope so it cannot replace release helpers.
var DeploymentMonitoring = deploymentMonitoring()

func MonitorFiles() map[string]any {
	files := map[string]any{}
	for _, key := range []string{"control.py", "continuity.py", "harbor-monitor.service", "harbor-monitor.timer"} {
		b, err := Assets.ReadFile(key)
		if err != nil {
			panic(err)
		}
		files[key] = string(b)
	}
	return files
}

func deploymentMonitoring() string {
	body, err := Assets.ReadFile("install.py")
	if err != nil {
		panic(err)
	}
	files, err := json.Marshal(MonitorFiles())
	if err != nil {
		panic(err)
	}
	return "def monitor_deployment(domain, route, units, tls):\n    " +
		strings.ReplaceAll(string(body), "\n", "\n    ") +
		"\n    return monitor_site(json.loads(" + strconv.Quote(string(files)) + "), domain, route, units, tls)\n"
}
