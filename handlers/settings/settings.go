package settings

import (
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/accountinput"
	"app/models"
)

type profile struct {
	Email  string `json:"email" transform:"lowercase"`
	Locale string `json:"locale"`
}

func (f *profile) Rules(r *web.Request) (validation.Rules, error) {
	return validation.For(f,
		accountinput.Email(&f.Email,
			model.Unique[models.User]().IgnoreCase().Ignore(models.CurrentUser(r)).Message("emailTaken")),
		accountinput.Locale(&f.Locale),
	), nil
}

type changePassword struct {
	CurrentPassword string `json:"current_password"`
	Password        string `json:"password"`
}

func (f *changePassword) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.CurrentPassword, accountinput.Required, rule.Message(auth.CurrentPassword, "invalidCurrentPassword")),
		accountinput.NewPassword(&f.Password),
	)
}

func Edit(*web.Request) *web.Response {
	return inertia.Render("settings/Index")
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[profile]()
	if err != nil {
		return web.Fail(err)
	}

	_, err = model.Query[models.User]().Where("id", "=", models.CurrentUser(r).ID).Update(r, db.Values{
		"email":             form.Email,
		"locale":            form.Locale,
		"email_verified_at": db.Raw("CASE WHEN email = ? THEN email_verified_at ELSE NULL END", form.Email),
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("email", "emailTaken")
		}
		return web.Fail(err)
	}

	inertia.Flash(r, "success", "profileUpdated")
	return web.RedirectRoute("settings.edit")
}

func UpdatePassword(r *web.Request) *web.Response {
	form, err := r.Validate[changePassword]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.UpdatePassword(r, form.Password); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "success", "passwordUpdated")
	return web.RedirectRoute("settings.edit")
}
