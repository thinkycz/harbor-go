package settings

import (
	"regexp"
	"strconv"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

func Show(r *web.Request) *web.Response { return inertia.Render("Settings", inertia.Props{}) }
func Store(r *web.Request) *web.Response {
	input, err := r.Bind[models.Preference]()
	if err != nil {
		return web.Abort(422)
	}
	port, err := strconv.Atoi(input.Port)
	if input.Port != "" && (err != nil || port < 1 || port > 65535) || !regexp.MustCompile(`^([a-zA-Z_][a-zA-Z0-9_.-]{0,63})?$`).MatchString(input.Username) || !regexp.MustCompile(`^8\.[0-9]$`).MatchString(input.PHP) || !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,60}$`).MatchString(input.Folder) {
		return web.Invalid("folder", "Check SSH user, port, PHP version and folder name.")
	}
	if input.KeyPath != "" && (!(strings.HasPrefix(input.KeyPath, "/") || strings.HasPrefix(input.KeyPath, "~/")) || strings.ContainsAny(input.KeyPath, "\r\n%$") || len(input.KeyPath) > 1024) {
		return web.Invalid("keyPath", "Enter a local path starting with / or ~/ only.")
	}
	p, err := models.Defaults(r)
	if err != nil {
		return web.Fail(err)
	}
	p.Username, p.Port, p.KeyPath, p.Folder, p.PHP = input.Username, input.Port, input.KeyPath, input.Folder, input.PHP
	if p.ID == 0 {
		err = model.Create(r, &p)
	} else {
		err = model.Save(r, &p)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/settings")
}
