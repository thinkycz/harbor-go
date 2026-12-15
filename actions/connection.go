package actions

import (
	"app/models"
	"app/services"
	"context"
	"go.laravel.com/date"
	"go.laravel.com/model"
)

// SaveConnection records the identity returned by the reviewed SSH probe.
func SaveConnection(ctx context.Context, s *models.Server, c services.Connection, id services.Identity, name, environment string) error {
	previous := *s
	if s.ID != 0 {
		if s.Host != c.Host || s.Port != c.Port {
			return ErrBusy
		}
		busy, err := model.Query[models.Operation]().WhereEq("server_id", s.ID).WhereIn("status", []string{"queued", "running", "unknown"}).Exists(ctx)
		if err != nil {
			return err
		}
		if busy {
			return ErrBusy
		}
	}
	s.Name, s.Environment, s.Host, s.Port, s.Username, s.KeyPath = name, environment, c.Host, c.Port, c.Username, c.KeyPath
	s.RemoteUser, s.OS, s.CheckedAt = id.User, id.OS, date.Now(ctx)
	if s.ID == 0 {
		return model.Create(ctx, s)
	}
	if err := model.Save(ctx, s); err != nil {
		return err
	}
	admin := services.From(ctx).Administrator
	if services.SessionScope(previous) == services.SessionScope(*s) {
		admin.Disconnect(previous)
	} else {
		admin.LockServer(previous)
	}
	return nil
}
