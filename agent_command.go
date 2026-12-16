package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

//go:embed actions/remote/custom.py
var customProgram string

func commandPreview(s models.Server, a toolArgs) (string, error) {
	if strings.TrimSpace(a.Command) == "" || len(a.Command) > 8192 || !path.IsAbs(a.Path) || len(a.Path) > 1024 || strings.TrimSpace(a.Purpose) == "" || len(a.Purpose) > 300 || a.Timeout < 1 || a.Timeout > 75 || s.RemoteUser == "" || s.RemoteUser == "root" && !a.Elevated {
		return "", errors.New("Specify an absolute working directory, purpose, exact command and 1–75 second timeout. Root requires separate approval.")
	}
	for _, v := range []string{a.Command, a.Path, a.Purpose, s.Name, s.Host, s.RemoteUser} {
		if strings.IndexFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return "", errors.New("Use printable single-line input for the command review.")
		}
	}
	user := s.RemoteUser
	if a.Elevated {
		user = "root"
	}
	return fmt.Sprintf("Custom SSH command · %s@%s (port %d, 0 uses SSH defaults)\nRun as: %s\nAdministrator: %t\nDirectory: %q\nTimeout: %d seconds\nPurpose: %q\n\nExact command (/bin/sh):\n%s\n\nThis may change server data. Harbor cannot guarantee rollback. Trusted servers share filtered output automatically. Otherwise sharing requires review.", s.RemoteUser, s.Host, s.Port, user, a.Elevated, a.Path, a.Timeout, a.Purpose, a.Command), nil
}

type commandOutput struct {
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
	ExitCode  *int   `json:"exitCode"`
	TimedOut  bool   `json:"timedOut"`
}

func runAgentCommand(ctx context.Context, s models.Server, q proposal) (object, error) {
	a := q.Args
	if _, e := commandPreview(s, a); e != nil {
		return nil, e
	}
	admin := services.From(ctx).Administrator
	if a.Elevated {
		switch admin.Status(s) {
		case "busy":
			return nil, actions.ErrBusy
		case "unlocked":
		default:
			return nil, services.ErrLocked
		}
	}
	if !services.AwaitStart(ctx, 3*time.Second) {
		return object{"status": "cancelled"}, nil
	}
	release, ok := services.ReserveServer(s.ID)
	if !ok {
		return nil, actions.ErrBusy
	}
	defer release()
	now := date.Now(ctx)
	op := models.Operation{ServerID: s.ID, Kind: "Custom SSH", Status: "running", Target: s.Name, StartedAt: &now}
	identity := "SSH user"
	if a.Elevated {
		identity = "Administrator · separately approved"
	}
	authorization := "Mac approval"
	if admin.Trust(s) == "trusted" {
		authorization = "Trusted server"
		if a.Elevated {
			identity = "Administrator"
		}
	}
	op.Steps = db.NewJSON([]models.Step{{Name: authorization, Status: "success", At: now, Detail: fmt.Sprintf("%s · %d second timeout", identity, a.Timeout)}})
	err := db.Transaction(ctx, func(tx context.Context) error {
		busy, e := model.Query[models.Operation]().WhereEq("server_id", s.ID).WhereIn("status", []string{"running", "queued", "unknown"}).Exists(tx)
		if e != nil || busy {
			return actions.ErrBusy
		}
		fresh, e := model.Find[models.Server](tx, s.ID)
		if e != nil || time.Now().After(q.Expires) || models.PlanDigest(fresh, models.Project{}, []any{q.Tool, a}) != q.Scope {
			return unavailable
		}
		return model.Create(tx, &op)
	})
	if err != nil {
		return nil, err
	}
	services.LinkOperation(ctx, op.ID)
	services.Stage(ctx, "Running reviewed SSH command")
	input := object{"command": a.Command, "directory": a.Path, "timeout": a.Timeout, "elevated": a.Elevated, "user": s.RemoteUser}
	run, cancel := context.WithTimeout(ctx, time.Duration(a.Timeout+12)*time.Second)
	defer cancel()
	stop := services.InterruptibleCommand(ctx, cancel)
	var raw []byte
	if a.Elevated {
		input["user"] = "root"
		data, _ := json.Marshal(input)
		program := "import json,base64\nargs=json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(data) + "'))\n" + customProgram
		raw, err = admin.Run(run, s, []byte(program), nil)
	} else {
		raw, err = services.From(ctx).Remote(run, s, customProgram, input)
	}
	stop()
	result, status, summary := commandOutcome(a.Elevated, raw, err)
	op.Status, op.Summary = status, summary
	end := date.Now(ctx)
	op.FinishedAt = &end
	op.Steps.V = append(op.Steps.V, models.Step{Name: "Remote execution", Status: op.Status, At: end, Detail: op.Summary})
	if model.Save(context.WithoutCancel(ctx), &op) != nil {
		services.Milestone(ctx, "unknown", "Verify command outcome")
		return object{"operationId": op.ID, "status": "unknown", "retrySafe": false, "nextAction": "Check Activity and verify the server independently."}, nil
	}
	answer := object{"operationId": op.ID, "status": op.Status, "summary": op.Summary, "truncated": result.Truncated}
	services.Milestone(ctx, op.Status, op.Summary)
	if result.ExitCode == nil && op.Status == "failed" {
		answer["status"] = "requires_authentication"
		answer["nextAction"] = "Resume administrator access in Harbor, then request a new plan. The command did not start."
	} else if op.Status == "unknown" {
		answer["retrySafe"] = false
		answer["nextAction"] = "Inspect the server independently before plan_acknowledge_command. Do not retry."
	} else {
		answer["exitCode"] = *result.ExitCode
		if result.Output != "" && len(result.Output) <= 24576 {
			if _, e := services.ServerDialog(ctx, s, "Share command output with the agent?", fmt.Sprintf("Review for credentials and private data. Cancel to keep output private. The command has already finished.\n%q", result.Output), "approve"); e == nil {
				answer["output"] = filteredText(result.Output)
			}
		}
	}
	return answer, nil
}

func commandResult(ctx context.Context, id int64) (object, error) {
	op, err := model.Find[models.Operation](ctx, id)
	if err != nil || op.Kind != "Custom SSH" {
		return nil, unavailable
	}
	return object{"operationId": op.ID, "serverId": op.ServerID, "status": op.Status, "summary": op.Summary, "finishedAt": op.FinishedAt, "outputStored": false, "retrySafe": false}, nil
}

// AdminSession returns ErrLocked only before sending the program to the helper.
func commandOutcome(elevated bool, raw []byte, err error) (commandOutput, string, string) {
	var result commandOutput
	if elevated && errors.Is(err, services.ErrLocked) {
		return result, "failed", "Administrator access unavailable. The command did not start."
	}
	if err != nil || json.Unmarshal(raw, &result) != nil || result.ExitCode == nil || result.TimedOut {
		return commandOutput{}, "unknown", "Outcome unknown. Inspect the server before any new request."
	}
	status := "success"
	if *result.ExitCode != 0 {
		status = "failed"
	}
	return result, status, fmt.Sprintf("Custom command exited with code %d.", *result.ExitCode)
}
