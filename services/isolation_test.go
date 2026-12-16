package services

import (
	"app/models"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestAccountReceiptCannotSubstituteProjectOrCarrySecrets(t *testing.T) {
	p := models.Project{Root: "/home/site/example"}
	key := fmt.Sprintf("hb_%x", sha256.Sum256([]byte(p.Root+"\npilot_one")))[:19]
	raw := "HARBOR_DB_1 pilot_one " + key + " verified " + strings.Repeat("a", 64)
	review, err := databaseResult(p, "db-verify", raw)
	if err != nil || review.Runtime != key || review.Migration != key+"_ddl" {
		t.Fatal(review, err)
	}
	for _, bad := range []string{raw + " extra", strings.Replace(raw, "pilot_one", "other", 1), strings.Replace(raw, "verified", "staged", 1), "", strings.Replace(raw, "pilot_one", "x;bad", 1)} {
		if _, err := databaseResult(p, "db-verify", bad); err == nil {
			t.Fatal("accepted invalid report")
		}
	}
}

func TestGroupRetainsOnlyConfirmedReceipts(t *testing.T) {
	targets := []DatabaseTarget{{Project: models.Project{Root: "/home/site/one"}, Schema: "first"}, {Project: models.Project{Root: "/home/site/two"}, Schema: "second"}}
	var lines []string
	for _, target := range targets {
		key := fmt.Sprintf("hb_%x", sha256.Sum256([]byte(target.Project.Root+"\n"+target.Schema)))[:19]
		lines = append(lines, "HARBOR_DB_1 "+target.Schema+" "+key+" verified "+strings.Repeat("a", 64)+"\r")
	}
	complete, err := databaseReceipts(targets, "db-isolate", strings.Join(lines, ""), nil)
	if err != nil || len(complete) != 2 {
		t.Fatal(err)
	}
	for i, line := range lines {
		records, err := databaseReceipts(targets, "db-isolate", line, fmt.Errorf("interrupted"))
		if err == nil || len(records) != 1-i {
			t.Fatal("incorrect partial receipt handling")
		}
	}
}

func TestSavedPermissionCheckBindsAccounts(t *testing.T) {
	s := models.Server{ID: 1}
	p := models.Project{ServerID: 1, ID: 8, Kind: "Laravel PHP", Root: "/home/site/app"}
	key := databaseIdentity(p, "site_db")
	r := models.ProjectReview{ID: 23, ServerID: 1, ProjectID: 8, Area: "database", State: "review", DatabaseName: "site_db", Runtime: key, Migration: key + "_ddl"}
	if !MatchesDatabase(s, p, r) {
		t.Fatal("known schema should remain available after an incomplete check")
	}
	for _, change := range []func(*models.ProjectReview){
		func(v *models.ProjectReview) { v.ProjectID++ }, func(v *models.ProjectReview) { v.ServerID++ }, func(v *models.ProjectReview) { v.Runtime += "other" }, func(v *models.ProjectReview) { v.Migration = "" }, func(v *models.ProjectReview) { v.DatabaseName = "other" },
	} {
		bad := r
		change(&bad)
		if MatchesDatabase(s, p, bad) {
			t.Fatal("accepted changed database identity")
		}
	}
	p.Root += "-new"
	if MatchesDatabase(s, p, r) {
		t.Fatal("accepted changed site root")
	}
}

func TestDatabaseVerificationStagesAreSafe(t *testing.T) {
	for _, name := range []string{"deployment_lock", "previous_accounts", "current_storage", "previous_connection", "health"} {
		stage := DatabaseStage(name)
		if !stage.Valid() || stage.Error() == "" || stage.Error() == name {
			t.Fatal(name)
		}
	}
	for _, s := range []string{"", "unknown", "current_storage secret", "previous_accounts\nprivate"} {
		stage := DatabaseStage(s)
		if stage.Valid() || strings.Contains(stage.Error(), "private") || strings.Contains(stage.Error(), "secret") {
			t.Fatal("untrusted step accepted")
		}
	}
}

func TestProvisionedDatabaseReceipt(t *testing.T) {
	p := models.Project{ID: 1, ServerID: 2, Root: "/var/www/app/app", Owner: "app", Kind: "Laravel PHP", Domain: "app.test"}
	p.Settings.V = models.Resource{"provision": strings.Repeat("a", 32), "profile": "laravel-production-v1", "php": "8.5", "current": p.Root + "/releases/one"}
	p.Links.V = map[string]string{"mysql:app": "exclusive"}
	p.Settings.V["profile"] = ""
	for _, env := range []string{"development", "staging", "production", ""} {
		p.Settings.V["environment"] = env
		if ProvisionedMySQL(p) != (env == "development" || env == "staging") {
			t.Fatal(env)
		}
	}
	p.Settings.V["profile"] = "laravel-production-v1"
	d := models.Deployment{ProjectID: p.ID, Status: "success", Candidate: p.Settings.V["current"], Revision: strings.Repeat("b", 40)}
	c := Connection{Username: "forge"}
	if _, err := databaseSpec(c, p, d, true); err != nil {
		t.Fatal(err)
	}
	if _, err := databaseSpec(c, p, d, false); err == nil {
		t.Fatal("managed account accepted for isolation")
	}
	raw := "HARBOR_DB_1 app app verified " + strings.Repeat("c", 64)
	r, err := databaseResult(p, "db-verify", raw)
	if err != nil || r.Runtime != "app" || r.Migration != "app" {
		t.Fatal(r, err)
	}
	for _, bad := range []string{"HARBOR_DB_1 other app verified ", "HARBOR_DB_1 app other verified "} {
		if _, err := databaseResult(p, "db-verify", bad+strings.Repeat("c", 64)); err == nil {
			t.Fatal("wrong owner or schema")
		}
	}
	d.Previous = p.Root + "/releases/zero"
	if _, err := databaseSpec(c, p, d, true); err != nil {
		t.Fatal(err)
	}
	d.Previous = "/other/releases/zero"
	if _, err := databaseSpec(c, p, d, true); err == nil {
		t.Fatal("unrelated release")
	}
	p.Links.V["mysql:app"] = "shared"
	if _, err := databaseResult(p, "db-verify", raw); err == nil {
		t.Fatal("shared database")
	}
}
