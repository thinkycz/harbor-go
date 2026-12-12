package passwordresets

import (
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/accountinput"
	"app/models"
)

type reset struct {
	Token    string `json:"token"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *reset) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Token, rule.Message(rule.Required, "invalidReset"), rule.Message(rule.Max(255), "invalidReset")),
		accountinput.Email(&f.Email),
		accountinput.NewPassword(&f.Password, rule.Confirmed.Message("passwordMismatch")),
	)
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("auth/ResetPassword", inertia.Props{"email": r.URL.Query().Get("email")})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[reset]()
	if err != nil {
		return web.Fail(err)
	}

	user, err := auth.ResetPassword[models.User](r, form.Email, form.Token, form.Password)
	if err != nil {
		var invalid *web.InputError
		if errors.As(err, &invalid) {
			return web.Invalid("email", "invalidReset")
		}
		return web.Fail(err)
	}
	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "success", "passwordReset")
	return web.RedirectRoute("dashboard")
}
