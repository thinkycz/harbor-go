package models

import "regexp"

var resetCommand = regexp.MustCompile(`(?i)\b(migrate:(fresh|reset|refresh)|db:wipe)\b`)
var forgeMacro = regexp.MustCompile(`\$\{?(FORGE_|CREATE_RELEASE|ACTIVATE_RELEASE|RESTART_QUEUES)`)
var secretAssignment = regexp.MustCompile(`(?im)(-----BEGIN [A-Z ]*PRIVATE KEY-----|://[^/\s]+:[^/\s]+@|\b[A-Z0-9_]*(PASSWORD|TOKEN|SECRET|API_KEY|PRIVATE_KEY)\s*=\s*["']?[^$"'\s])`)

func InvalidStep(script string) string {
	switch {
	case resetCommand.MatchString(script):
		return "Database reset commands are blocked. Review the migration plan."
	case len(script) > 16384 || forgeMacro.MatchString(script):
		return "Use native shell commands without Forge macros (16 KB per step)."
	case secretAssignment.MatchString(script):
		return "Keep credentials outside deployment scripts."
	}
	return ""
}
