package main

import (
	"app/services"
	"context"
	"testing"
)

func TestCommandOutcome(t *testing.T) {
	for _, tc := range []struct {
		name     string
		elevated bool
		raw      string
		err      error
		status   string
		exited   bool
	}{
		{"locked before dispatch", true, "", services.ErrLocked, "failed", false},
		{"lost reply", true, "", services.ErrSessionLost, "unknown", false},
		{"timeout", true, "", context.DeadlineExceeded, "unknown", false},
		{"remote timeout", true, `{"exitCode":124,"timedOut":true}`, nil, "unknown", false},
		{"nonzero", true, `{"exitCode":1}`, nil, "failed", true},
		{"normal", false, `{"exitCode":0}`, nil, "success", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, status, _ := commandOutcome(tc.elevated, []byte(tc.raw), tc.err)
			if status != tc.status || (result.ExitCode != nil) != tc.exited {
				t.Fatal(status, result)
			}
		})
	}
}
