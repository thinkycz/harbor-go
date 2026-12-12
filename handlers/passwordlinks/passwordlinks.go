package passwordlinks

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/handlers/accountinput"
	"app/models"
)

type requestLink struct {
	Email string `json:"email" transform:"lowercase"`
}

func (f *requestLink) Rules() validation.Rules {
	return validation.For(f, accountinput.Email(&f.Email))
}

func Create(*web.Request) *web.Response {
	return inertia.Render("auth/ForgotPassword")
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[requestLink]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.SendResetLink[models.User](r, form.Email); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "success", "resetLinkSent")
	return web.RedirectRoute("password.request")
}
