package adminsessions

import (
	"app/commands"
	"app/models"
	"app/services"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"strconv"
)

func Show(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	port := "SSH default"
	if s.Port != 0 {
		port = strconv.Itoa(s.Port)
	}
	bootstrapScope := ""
	if s.RemoteUser == "root" {
		next := s
		next.RemoteUser, next.Username = "harboradmin", "harboradmin"
		bootstrapScope = services.SessionScope(next)
	}
	return web.JSON(map[string]string{
		"bootstrapScope": bootstrapScope,
		"trust":          services.From(r).Administrator.Trust(s),
		"socket":         commands.TerminalSocket,
		"scope":          services.SessionScope(s),
		"state":          services.From(r).Administrator.Status(s),
		"user":           s.RemoteUser,
		"port":           port,
		"host":           s.Host,
	}).WithHeader("Cache-Control", "no-store")
}
