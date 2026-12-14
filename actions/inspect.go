package actions

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"

	"go.laravel.com/model"

	"app/models"
	"app/services"
)

//go:embed remote/inspect.py
var inspectScript string

func Inspect(ctx context.Context, p models.Project, source string) (string, error) {
	s, err := model.Find[models.Server](ctx, p.ServerID)
	if err != nil {
		return "", err
	}
	result, err := inspectSource(ctx, s, p, source)
	if err == nil && source == "revision" {
		err = models.RecordPublished(ctx, s, p, result)
	}
	return result, err
}
func inspectSource(ctx context.Context, s models.Server, p models.Project, source string) (string, error) {
	var err error
	if source == "revision" && p.Owner != s.RemoteUser && p.Settings.V["provision"] != "" {
		if services.From(ctx).Administrator.Status(s) != "unlocked" {
			return "", services.ErrLocked
		}
		var result struct {
			Text string `json:"text"`
		}
		err = privileged(ctx, s, ownership+"\n"+inspectScript, map[string]any{"project": p, "source": source}, &result)
		return result.Text, err
	}
	out, err := services.From(ctx).Remote(ctx, s, ownership+"\n"+inspectScript, map[string]any{"project": p, "source": source})
	if err != nil {
		return "", err
	}
	var response struct {
		Text string `json:"text"`
	}
	if len(out) > 128000 || json.Unmarshal(out, &response) != nil {
		return "", errors.New("Invalid inspection result")
	}
	return response.Text, nil
}
