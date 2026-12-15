package commands

import (
	"app/actions"
	"app/models"
	"app/services"
	"context"
	"errors"
	"fmt"
	"go.laravel.com/model"
)

var ErrDatabaseChanged = errors.New("The saved database or release changed. Refresh the website before checking permissions.")

type DatabaseCheck struct {
	Digest  string
	Summary string
	target  services.DatabaseTarget
}

// Resolve the schema from the last local receipt, never from an agent or web field.
// The remote helper also checks the root-owned receipt before using either account.
func PrepareDatabaseCheck(ctx context.Context, s models.Server, p models.Project) (DatabaseCheck, error) {
	last, err := models.LatestReview(ctx, p, "database")
	managed := services.ProvisionedMySQL(p) && p.ServerID == s.ID && p.Owner != s.RemoteUser
	if err != nil || !(managed && last.ID == 0) && !services.MatchesDatabase(s, p, last) {
		return DatabaseCheck{}, errors.New("No matching database record for this website. Review the website mapping and account setup in Databases.")
	}
	d, err := databaseDeployment(ctx, p)
	if err != nil || d.Status != "success" || d.Candidate == "" || !managed && d.Previous == "" || d.Candidate != p.Settings.V["current"] {
		return DatabaseCheck{}, errors.New("Refresh inventory and check the current and previous releases before verifying access.")
	}
	legacy := actions.LegacyRebuild(ctx, p, d)
	scope := "Check runtime access, migration account lock and both releases."
	if legacy {
		scope += " For older receipts, corroborate the source against deployment history and both storage directories."
	}
	if managed {
		last.DatabaseName = p.Owner
		scope = "Check the original provisioning record, schema-scoped MySQL owner grants and active release."
		if d.Previous != "" {
			scope += " Also check the previous release."
		} else if d.RequestID != p.Settings.V["provision"] {
			return DatabaseCheck{}, errors.New("Missing previous release for a subsequent deployment")
		}
	}
	return DatabaseCheck{
		Digest:  models.PlanDigest(s, p, []any{"db-verify", legacy, last.ID, last.DatabaseName, last.Runtime, last.Migration, d.ID, d.Revision, d.Candidate, d.Previous, d.Settings.V["sourceSchema"], d.Settings.V["sourceRevision"], d.Settings.V["switchSchema"]}),
		Summary: fmt.Sprintf("Verify database permissions for %s on %s (%s)\nDatabase   %s\n\n%s No permissions, credentials or application files will change.", p.Domain, s.Name, s.Host, last.DatabaseName, scope),
		target:  services.DatabaseTarget{Project: p, Deployment: d, Schema: last.DatabaseName, LegacyRebuild: legacy},
	}, nil
}

func VerifyDatabase(ctx context.Context, serverID, projectID int64, digest string) error {
	s, err := model.Find[models.Server](ctx, serverID)
	if err != nil {
		return ErrDatabaseChanged
	}
	p, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Find(ctx, projectID)
	if err != nil {
		return ErrDatabaseChanged
	}
	check, err := PrepareDatabaseCheck(ctx, s, p)
	if err != nil || digest == "" || check.Digest != digest {
		return ErrDatabaseChanged
	}
	if services.From(ctx).Administrator.Status(s) != "unlocked" {
		return services.ErrLocked
	}
	if busy, err := actions.Busy(ctx, p.ID); err != nil || busy {
		return actions.ErrBusy
	}
	ctx = services.WithDatabaseSession(ctx, s, func(_ string, question, hidden bool) ([]byte, error) {
		if question || hidden {
			return nil, errors.New("unexpected verification request")
		}
		return nil, nil
	})
	return runDatabaseCheck(ctx, s, check)
}

func runDatabaseCheck(ctx context.Context, s models.Server, check DatabaseCheck) error {
	task := AdminTask{task: "db-verify", server: s.ID, project: check.target.Project.ID}
	reviews, err := services.RunDatabaseTasks(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}, task.task, []services.DatabaseTarget{check.target})
	var review models.ProjectReview
	if err == nil {
		review = reviews[0]
	}
	return task.saveDatabase(ctx, s, check.target.Project, review, err)
}
