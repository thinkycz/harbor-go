package actions

import (
	"app/models"
	"testing"
)

func TestInteractivePostgres(t *testing.T) {
	spec := models.Plan{ServerID: 1, Name: "Example", Owner: "example", Root: "/var/www/example/example", Kind: "Laravel Go", Repo: "git@github.com:org/example.git", Branch: "main", Domain: "example.org", TLS: true, Workers: 1, Instances: 1, Scheduler: true}
	p, err := PostgresProject(spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Links.V) != 7 || p.Links.V["postgres:example"] != "exclusive" || p.Settings.V["migrate"] != "./app migrate --force" {
		t.Fatal(p)
	}
	if _, err := QueueDeployment(t.Context(), p, "", nil, ""); err == nil {
		t.Fatal("unattended deploy accepted")
	}
	for _, bad := range []string{"*.example.org", "example.org;whoami", "example.org/../../test", "-example.org"} {
		spec.Domain = bad
		if _, err := PostgresProject(spec); err == nil {
			t.Fatal(bad)
		}
	}
}
