package feature_test

import (
	"app/handlers/readiness"
	"app/models"
	"app/tests"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"testing"
)

func TestReadinessRequiresScopedEvidence(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "fixture", RemoteUser: "owner", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	report, err := readiness.Build(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	url := "/servers/1/readiness"
	c.GetJSON(url).AssertOK().AssertJSONPath("decision", "NO-GO")
	input := map[string]any{"key": "observation", "scope": report.Groups[0].Scope, "reference": "review 1"}
	c.PostJSON(url, input).AssertStatus(422)
	input["key"] = "console"
	input["projectId"] = 5
	c.PostJSON(url, input).AssertStatus(422)
	input["projectId"] = 0
	c.PostJSON(url, input).AssertOK()
	c.GetJSON(url).AssertJSONPath("groups.0.checks.3.passed", true)
	input["revoke"] = true
	c.PostJSON(url, input).AssertOK()
	c.GetJSON(url).AssertJSONPath("groups.0.checks.3.passed", false)
	c.Get("/servers/1/handover").AssertOK()
}

func TestObservationWaitsForHandoverButNotScheduledRenewal(t *testing.T) {
	r := readiness.Report{Groups: []readiness.Group{{Checks: []readiness.Check{{Key: "observation"}, {Key: "terms"}, {Key: "offline"}}}, {Checks: []readiness.Check{{Key: "rotation"}, {Key: "release"}}}}}
	if readiness.BeforeObservation(r) == nil {
		t.Fatal("unverified release allowed")
	}
	r.Groups[1].Checks[1].Passed = true
	if err := readiness.BeforeObservation(r); err != nil {
		t.Fatal(err)
	}
}
