package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestAccountRoutesProtectGuests(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertRedirect("/login").
		AssertInertia("auth/Login").AssertProp("app.locale", "cs").AssertProp("auth.user", nil)

	for _, path := range []string{"/dashboard", "/settings", "/verify-email"} {
		client.Get(path).AssertRedirect("/login")
	}
	for _, path := range []string{"/logout", "/settings/profile", "/settings/password", "/verify-email"} {
		client.Post(path, nil).AssertRedirect("/login")
	}
}

func TestRegistrationSignsInAndRejectsDuplicateEmail(t *testing.T) {
	client := tests.New(t)
	values := url.Values{
		"email":                 {"  Taylor@Example.com  "},
		"locale":                {"sk"},
		"password":              {"password1"},
		"password_confirmation": {"password1"},
	}

	invalid := url.Values{
		"email":                 {"taylor@example.com"},
		"locale":                {"fr"},
		"password":              {"password1"},
		"password_confirmation": {"different"},
	}
	client.From("/register").Post("/register", invalid).
		AssertRedirectBackWithErrors("locale", "password").
		AssertSessionMissingInput("password").
		AssertSessionMissingInput("password_confirmation")

	client.Post("/register", values).AssertRedirect("/dashboard").AssertAuthenticated().
		AssertInertia("Dashboard").
		AssertProp("auth.user.email", "taylor@example.com").
		AssertProp("auth.user.locale", "sk").
		AssertProp("auth.user.email_verified_at", nil).
		AssertPropMissing("auth.user.password").
		AssertPropMissing("auth.user.remember_token")
	client.AssertDatabaseHas("users", db.Values{"name": "taylor", "email": "taylor@example.com", "locale": "sk"})
	client.Get("/").AssertRedirect("/dashboard")
	client.Get("/login").AssertRedirect("/dashboard")

	client.NewBrowser().From("/register").Post("/register", values).
		AssertRedirectBackWithErrors("email").AssertInvalidMessage("email", "emailTaken")
}

func TestLoginReturnsToIntendedPageAndLogoutClearsSession(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(user *models.User) {
		user.Email = "Legacy@Example.com"
	})
	client.Get("/settings").AssertRedirect("/login")
	client.From("/login").Post("/login", url.Values{"email": {"legacy@example.com"}, "password": {"wrong"}}).
		AssertRedirectBackWithErrors("email").AssertInvalidMessage("email", "invalidCredentials")
	client.Post("/login", url.Values{"email": {"LEGACY@EXAMPLE.COM"}, "password": {"password"}}).
		AssertRedirect("/settings").AssertAuthenticated().AssertInertia("settings/Index")
	client.Post("/logout", nil).AssertRedirect("/login").AssertGuest()
	client.Get("/settings").AssertRedirect("/login")
}

func TestLoginThrottlesRepeatedFailures(t *testing.T) {
	client := tests.New(t)
	values := url.Values{"email": {"nobody@example.com"}, "password": {"wrong"}}
	for range 5 {
		client.From("/login").Post("/login", values).AssertInvalidMessage("email", "invalidCredentials")
	}

	client.From("/login").Post("/login", values).AssertInvalidMessage("email", "loginThrottled")
}

func TestChangingPasswordKeepsCurrentSessionAndRevokesOthers(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	login := url.Values{"email": {user.Email}, "password": {"password"}}
	other := client.NewBrowser()
	client.Post("/login", login).AssertAuthenticated()
	other.Post("/login", login).AssertAuthenticated()

	client.From("/settings").Post("/settings/password", url.Values{
		"current_password": {"wrong"},
		"password":         {"password2"},
	}).AssertRedirectBackWithErrors("current_password").
		AssertSessionMissingInput("current_password").AssertSessionMissingInput("password")
	other.Get("/dashboard").AssertOK()

	client.Post("/settings/password", url.Values{
		"current_password": {"password"},
		"password":         {"password2"},
	}).AssertRedirect("/settings").AssertAuthenticated().AssertFlash("success", "passwordUpdated")

	client.Get("/dashboard").AssertOK()
	other.Get("/dashboard").AssertRedirect("/login")
	other.From("/login").Post("/login", login).AssertInvalid("email")
	login.Set("password", "password2")
	other.Post("/login", login).AssertAuthenticated()
}

func TestProfileLocaleUpdatesAndEmailChangesClearVerification(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(user *models.User) {
		user.Email = "profile@example.com"
	})
	client.Create(factories.User, func(user *models.User) { user.Email = "another@example.com" })
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertAuthenticated()

	client.Post("/settings/profile", url.Values{"email": {user.Email}, "locale": {"sk"}}).
		AssertRedirect("/settings").AssertInertia("settings/Index").
		AssertProp("app.locale", "sk").AssertProp("auth.user.locale", "sk").
		AssertFlash("success", "profileUpdated")
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "email_verified_at": user.EmailVerifiedAt, "locale": "sk"})

	client.From("/settings").Post("/settings/profile", url.Values{"email": {"ANOTHER@example.com"}, "locale": {"fr"}}).
		AssertRedirectBackWithErrors("email", "locale")
	client.Post("/settings/profile", url.Values{"email": {"NEW@example.com"}, "locale": {"en"}}).
		AssertRedirect("/settings").AssertProp("auth.user.email", "new@example.com").
		AssertProp("auth.user.email_verified_at", nil).AssertProp("app.locale", "en")
}
