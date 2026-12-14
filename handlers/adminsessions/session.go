package adminsessions

import (
	"app/commands"
	"app/models"
	"app/services"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]string{
		"socket": commands.TerminalSocket,
		"scope":  services.SessionScope(s),
		"state":  services.From(r).Administrator.Status(s),
		"user":   s.RemoteUser,
		"host":   s.Host,
	}).WithHeader("Cache-Control", "no-store")
}
