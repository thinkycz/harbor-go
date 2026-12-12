package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/tests"
)

func TestDefaultSeederCreatesThePHPStarterDemoLogin(t *testing.T) {
	client := tests.New(t)
	client.Seed().Seed().AssertDatabaseCount("users", 1)

	client.Post("/login", url.Values{"email": {"test@test.com"}, "password": {"password"}}).
		AssertRedirect("/dashboard").AssertAuthenticated().AssertProp("auth.user.email", "test@test.com")
}

func TestDefaultSeederSkipsDatabasesWithUsers(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User)

	client.Seed().AssertDatabaseCount("users", 1).
		AssertDatabaseMissing("users", db.Values{"email": "test@test.com"})
}

func TestDefaultSeederSkipsStagingAndProduction(t *testing.T) {
	for _, environment := range []string{"staging", "production"} {
		t.Run(environment, func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": environment}))
			client.Seed().AssertDatabaseCount("users", 0)
		})
	}
}
