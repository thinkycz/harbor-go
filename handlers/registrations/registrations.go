package registrations

import (
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/accountinput"
	"app/models"
)

type registration struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Locale   string `json:"locale"`
}

func (f *registration) Rules() validation.Rules {
	return validation.For(f,
		accountinput.Email(&f.Email,
			model.Unique[models.User]().IgnoreCase().Message("emailTaken")),
		accountinput.NewPassword(&f.Password, rule.Confirmed.Message("passwordMismatch")),
		accountinput.Locale(&f.Locale),
	)
}

func Create(*web.Request) *web.Response {
	return inertia.Render("auth/Register")
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[registration]()
	if err != nil {
		return web.Fail(err)
	}

	password, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}
	name, _, _ := strings.Cut(form.Email, "@")
	user := models.User{Name: name, Email: form.Email, Password: password, Locale: form.Locale}
	if err := model.Create(r, &user); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("email", "emailTaken")
		}
		return web.Fail(err)
	}
	if err := auth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("dashboard")
}
