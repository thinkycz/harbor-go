package actions

import (
	"app/services"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"

	"app/models"
)

func TestPublicRouteIsolation(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "169.254.169.254", "10.0.0.1", "::1", "fc00::1", "::ffff:192.168.1.1", "100.64.1.1", "2002:7f00:1::", "64:ff9b::a00:1"} {
		if publicAddress(netip.MustParseAddr(addr)) {
			t.Errorf("accepted %s", addr)
		}
	}
	if !publicAddress(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("public address rejected")
	}
	sites := report{Items: []models.Resource{{"domains": "localhost demo.test _ *.example.org", "state": "Enabled"}, {"domains": "disabled.example.org", "state": "Disabled"}}}
	if len(publicChecks(t.Context(), sites).Items) > 0 {
		t.Fatal("unexpected target")
	}
	if publicChecks(t.Context(), report{Issue: "offline"}).Issue == "" {
		t.Fatal("lost access failure")
	}
}

func TestPublicRouteHistory(t *testing.T) {
	for _, code := range []int{200, 302, 500} {
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		item := probeDomain(t.Context(), s.Client(), strings.TrimPrefix(s.URL, "https://"), "https")
		s.Close()
		if (item["lastSuccess"] != "") != (code < 400) || item["ms"] == "" || item["expires"] == "" || code == 500 && item["state"] != "Degraded" {
			t.Fatalf("bad observation %v", item)
		}
	}
}

func TestUbuntuRoute(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_LAB_TEST") != "1" {
		t.Skip("requires disposable lab tunnel")
	}
	rows := publicChecks(t.Context(), report{Items: []models.Resource{{"domains": "app.test missing.test external.example", "state": "Enabled"}}})
	if len(rows.Items) != 1 || rows.Items[0]["name"] != "app.test" || rows.Items[0]["status"] != "200" {
		t.Fatal(rows)
	}
}
