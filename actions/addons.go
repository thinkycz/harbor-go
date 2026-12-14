package actions

import (
	"app/models"
	"app/services"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"time"
)

//go:embed remote/addons.py
var addonScript string

type ServiceStatus struct {
	State   string `json:"state"`
	Version string `json:"version"`
	Count   int    `json:"count"`
	Memory  string `json:"memory"`
}

func ServiceReview(p models.Project, name, action, class string) (string, error) {
	if (name != "mailpit" && name != "meilisearch") || p.Settings.V[name] != "yes" || p.Links.V["managed:harbor-"+p.Owner+"-"+name+".service"] != "exclusive" || !regexp.MustCompile("^[a-f0-9]{32}$").MatchString(p.Settings.V["provision"]) {
		return "", errors.New("Unmanaged service")
	}
	switch action {
	case "status", "restart", "stop", "start":
	case "open", "clear":
		if name != "mailpit" {
			return "", errors.New("Choose Mailpit")
		}
	case "reindex":
		if name != "meilisearch" || !regexp.MustCompile(`^App\\Models\\[A-Za-z][A-Za-z0-9_]*$`).MatchString(class) {
			return "", errors.New("Choose a Scout model under App Models")
		}
	default:
		return "", errors.New("Unknown service operation")
	}
	detail := ""
	if action == "clear" {
		detail = " · Permanently delete all captured messages"
	}
	if action == "reindex" {
		detail = " · Import " + class + " through Laravel Scout"
	}
	return fmt.Sprintf("%s · %s · %s%s", p.Domain, name, action, detail), nil
}
func ServiceAction(ctx context.Context, s models.Server, p models.Project, name, action, class string) (ServiceStatus, error) {
	var r struct {
		ServiceStatus
		Port   int    `json:"port"`
		Secret string `json:"secret"`
	}
	if _, e := ServiceReview(p, name, action, class); e != nil {
		return ServiceStatus{}, e
	}
	if p.ServerID != s.ID || services.From(ctx).Administrator.Status(s) != "unlocked" {
		return ServiceStatus{}, services.ErrLocked
	}
	services.Stage(ctx, "Check managed "+name+" ownership and health")
	e := privilegedWithin(ctx, s, addonScript+"\nprint(json.dumps(service_action(args)))", map[string]string{"owner": p.Owner, "domain": p.Domain, "token": p.Settings.V["provision"], "name": name, "action": action, "model": class, "current": p.Settings.V["current"]}, &r, 3*time.Minute)
	if e == nil && action == "open" {
		e = services.OpenInbox(ctx, s, r.Port, r.Secret)
	}
	return r.ServiceStatus, e
}
