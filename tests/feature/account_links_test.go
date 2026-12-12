package feature_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestPasswordRecoveryUsesSingleUseLinksAndRevokesExistingSessions(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User)
	existing := client.NewBrowser()
	existing.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertAuthenticated()

	client.Post("/forgot-password", url.Values{"email": {"unknown@example.com"}}).
		AssertRedirect("/forgot-password").AssertFlash("success", "resetLinkSent")
	emails.AssertQueuedTimes[auth.ResetPasswordEmail](0)

	client.Post("/forgot-password", url.Values{"email": {user.Email}}).
		AssertRedirect("/forgot-password").AssertFlash("success", "resetLinkSent")

	sent := emails.Queued[auth.ResetPasswordEmail]()
	if len(sent) != 1 {
		t.Fatalf("queued %d reset emails, want 1", len(sent))
	}
	link := mailLink(t, sent[0].Mailable.URL)
	client.Get(link.RequestURI()).AssertInertia("auth/ResetPassword").
		AssertProp("email", user.Email).AssertPropMissing("token")

	values := url.Values{
		"email":                 {user.Email},
		"token":                 {strings.TrimPrefix(link.Path, "/reset-password/")},
		"password":              {"password2"},
		"password_confirmation": {"password2"},
	}
	client.Post("/reset-password", values).AssertRedirect("/dashboard").AssertAuthenticated().
		AssertFlash("success", "passwordReset")
	existing.Get("/dashboard").AssertRedirect("/login")

	client.NewBrowser().From(link.RequestURI()).Post("/reset-password", values).
		AssertRedirectBackWithErrors("email").AssertInvalidMessage("email", "invalidReset").
		AssertSessionMissingInput("token").AssertSessionMissingInput("password")
}

func TestPasswordResetLinkExpires(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User)
	client.Post("/forgot-password", url.Values{"email": {user.Email}}).AssertValid()
	sent := emails.Queued[auth.ResetPasswordEmail]()
	if len(sent) != 1 {
		t.Fatalf("queued %d reset emails, want 1", len(sent))
	}
	link := mailLink(t, sent[0].Mailable.URL)
	client.Travel(61 * time.Minute)
	client.From(link.RequestURI()).Post("/reset-password", url.Values{
		"email":                 {user.Email},
		"token":                 {strings.TrimPrefix(link.Path, "/reset-password/")},
		"password":              {"password2"},
		"password_confirmation": {"password2"},
	}).AssertRedirectBackWithErrors("email").AssertGuest()
}

func TestVerificationRequiresMatchingAccountAndReturnsAfterLogin(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User.State(factories.Unverified))
	other := client.Create(factories.User.State(factories.Unverified))
	login := url.Values{"email": {user.Email}, "password": {"password"}}
	client.Post("/login", login).AssertAuthenticated()

	client.Post("/verify-email", nil).AssertRedirect("/verify-email").
		AssertInertia("auth/VerifyEmail").AssertFlash("success", "verificationSent")
	sent := emails.Queued[auth.VerificationEmail]()
	if len(sent) != 1 {
		t.Fatalf("queued %d verification emails, want 1", len(sent))
	}
	link := mailLink(t, sent[0].Mailable.URL).RequestURI()

	client.NewBrowser().ActingAs(&other).Get(link).AssertRedirect("/verify-email").
		AssertFlash("error", "invalidVerificationLink")
	client.Get(link+"&tampered=1").AssertRedirect("/verify-email").AssertFlash("error", "invalidVerificationLink")
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "email_verified_at": nil})

	fresh := client.NewBrowser()
	fresh.Get(link).AssertRedirect("/login")
	fresh.Post("/login", login).AssertRedirect(link).AssertInertia("Dashboard").AssertFlash("success", "emailVerified")
	verified, err := model.Find[models.User](fresh.Context(), user.ID)
	if err != nil || verified.EmailVerifiedAt == nil {
		t.Fatalf("expected a stored verification timestamp, got %v, %v", verified.EmailVerifiedAt, err)
	}
	fresh.Get("/dashboard").AssertProp("auth.user.email_verified_at", verified.EmailVerifiedAt.Format(time.RFC3339Nano))
	fresh.Get(link).AssertRedirect("/dashboard")
}

func TestVerificationRejectsExpiredAndOldAddressLinks(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User.State(factories.Unverified))
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertAuthenticated()
	client.Post("/verify-email", nil).AssertValid()

	sent := emails.Queued[auth.VerificationEmail]()
	if len(sent) != 1 {
		t.Fatalf("queued %d verification emails, want 1", len(sent))
	}
	link := mailLink(t, sent[0].Mailable.URL).RequestURI()
	client.Post("/settings/profile", url.Values{"email": {"updated@example.com"}, "locale": {"en"}}).
		AssertRedirect("/settings")
	client.Get(link).AssertRedirect("/verify-email").AssertFlash("error", "invalidVerificationLink")

	client.Post("/verify-email", nil).AssertValid()
	sent = emails.Queued[auth.VerificationEmail]()
	if len(sent) != 2 {
		t.Fatalf("queued %d verification emails, want 2", len(sent))
	}
	currentLink := mailLink(t, sent[1].Mailable.URL).RequestURI()
	client.Travel(61 * time.Minute)
	client.Get(currentLink).AssertRedirect("/verify-email").AssertFlash("error", "invalidVerificationLink")
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "email_verified_at": nil})
}

func mailLink(t *testing.T, rawURL string) *url.URL {
	t.Helper()
	link, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("invalid link in queued mail: %v", err)
	}
	return link
}
