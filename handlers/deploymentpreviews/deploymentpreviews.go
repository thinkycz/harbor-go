package deploymentpreviews

import (
	"app/actions"
	"app/handlers/deployments"
	"app/models"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"regexp"
	"strings"
	"time"
)

func Store(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[deployments.Request]()
	if err != nil {
		return web.Fail(err)
	}
	if !regexp.MustCompile("^[a-f0-9]{32}$").MatchString(form.Token) {
		return web.Abort(422)
	}
	s, err := model.Find[models.Server](r, p.ServerID)
	if err != nil {
		return web.Fail(err)
	}
	revision, err := actions.Inspect(r, p, "revision")
	revision = strings.TrimSpace(revision)
	if err != nil || !regexp.MustCompile("^([a-f0-9]{40}|[a-f0-9]{64})$").MatchString(revision) {
		return web.Abort(502)
	}
	form.ExpectedRevision = revision
	form.ReviewedAt = p.UpdatedAt.Format(time.RFC3339Nano)
	plan := models.OperationPlan{ServerID: s.ID, ProjectID: p.ID, Task: "deploy", Ticket: form.Token, Digest: form.Digest(s, p), State: "ready"}
	if err := model.Create(r, &plan); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]string{"revision": revision}).WithHeader("Cache-Control", "no-store")
}
