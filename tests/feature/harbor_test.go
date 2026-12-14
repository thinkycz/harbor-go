package feature_test

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"app/services"
	"app/tests"
)

func TestLocalDashboard(t *testing.T) {
	c := tests.New(t)
	c.Get("/").AssertOK().AssertInertia("Dashboard").AssertPropMissing("auth")
	c.Get("/up").AssertOK()
	c.Get("http://untrusted.example/").AssertStatus(403)
	for _, path := range []string{"/login", "/register", "/forgot-password", "/settings/profile", "/verify-email"} {
		c.Get(path).AssertStatus(404)
	}
	c.WithHeader("Origin", "https://foreign.example").Post("/servers", nil).AssertStatus(403)
	c.WithHeader("Sec-Fetch-Site", "cross-site").Get("/servers").AssertStatus(403)
	c.WithHeader("Sec-Fetch-Site", "").Post("/servers", nil).AssertStatus(419)
}

func TestServerConnection(t *testing.T) {
	c := tests.New(t)
	calls := 0
	services.From(c.Context()).Probe = func(ctx context.Context, in services.Connection) (services.Identity, error) {
		calls++
		if in.Host != "my-host" || in.KeyPath != "~/.ssh/private-ref" {
			t.Fatalf("incorrect SSH args: %v", in)
		}
		if calls == 1 {
			return services.Identity{}, errors.New("Access denied")
		}
		return services.Identity{User: "forge", OS: "Ubuntu", Sudo: true}, nil
	}
	form := url.Values{"host": {"my-host"}, "name": {"Web"}, "environment": {"production"}, "keyPath": {"~/.ssh/private-ref"}}
	c.From("/servers").Post("/servers", form).AssertRedirectBackWithErrors("host")
	c.From("/servers").Post("/server-connection-tests", form).AssertRedirect("/servers")
	c.Post("/servers", form).AssertRedirect("/servers")
	c.Get("/servers").AssertInertia("Servers").AssertProp("servers.0.name", "Web").AssertProp("servers.0.remoteUser", "forge").AssertPropMissing("servers.0.keyPath")
	c.From("/servers").Post("/servers", form).AssertRedirectBackWithErrors("name")
	form.Set("host", "-oProxyCommand=invalid")
	c.From("/servers").Post("/servers", form).AssertRedirectBackWithErrors("host")
	if calls != 4 {
		t.Fatalf("unexpected probes: %d", calls)
	}
}
