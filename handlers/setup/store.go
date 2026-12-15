package setup

import (
	"app/actions"
	"app/handlers/activity"
	"app/models"
	"app/services"
	"context"
	"encoding/json"
	"go.laravel.com/model"
	"go.laravel.com/web"

	_ "embed"
	"errors"
	"regexp"
)

//go:embed install.py
var install string
var planPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+.:_-]*( [a-z0-9][a-z0-9+.:_-]*)*$`)

func Store(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		Tool string `json:"tool"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	switch form.Tool {
	case "git", "nginx", "supervisorctl", "certbot", "crontab":
	default:
		return web.Abort(422)
	}
	if !services.ManagementOS(s.OS) {
		return web.Abort(422)
	}
	return activity.Run(r, s.ID, "Set up "+form.Tool+" · "+s.Name, func(ctx context.Context) (any, error) {
		admin := services.From(ctx).Administrator
		tool, _ := json.Marshal(form.Tool)
		approved := false
		_, err := admin.Run(ctx, s, []byte("tool="+string(tool)+"\n"+install), func(plan string, ask, hidden bool) ([]byte, error) {
			if !ask || hidden || approved || len(plan) > 2800 || !planPattern.MatchString(plan) {
				return nil, errors.New("invalid package plan")
			}
			_, e := services.ServerDialog(ctx, s, "Install "+form.Tool+" on "+s.Name+"?", "New packages and dependencies\n"+plan+"\n\nServices may start and bind ports. Existing packages will not be upgraded or removed.", "approve")
			if e != nil {
				return []byte("cancel"), nil
			}
			approved = true
			services.Stage(ctx, "Installing reviewed packages and verifying the executable")
			return []byte("install"), nil
		})
		if err == nil && !approved {
			services.Milestone(ctx, "cancelled", "Setup cancelled")
		} else {
			services.Finish(ctx, err)
		}
		message := "Installed and verified " + form.Tool + ". Refreshing inventory."
		if err != nil {
			message = "Installation did not complete. Check sudo access, package indexes and pending updates before retrying."
		} else if !approved {
			message = "Installation cancelled."
		}
		if approved {
			_, _ = actions.QueueScan(ctx, s)
		}
		return map[string]string{"message": message}, err
	})
}
