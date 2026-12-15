package services

import (
	"app/models"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/model"
)

//go:embed site_files.py
var siteFilesScript string

type SiteProof struct {
	Binding              string `json:"binding"`
	Environment          bool   `json:"environment"`
	Uploads              bool   `json:"uploads"`
	ConfigurationMatched bool   `json:"configurationMatched"`
	Cached               bool   `json:"cached"`
	Synchronous          bool   `json:"synchronous"`
	ApplicationKey       bool   `json:"applicationKey"`
	Worker               bool   `json:"worker"`
	Schedule             bool   `json:"schedule"`
	Entry                bool   `json:"entry"`
}

func SiteBinding(s models.Server, p models.Project, live models.Resource) string {
	data, _ := json.Marshal([]any{models.RepositoryScope(s, p), p.Kind, p.Domain, live["current"], live["revision"], live["environment"], live["storage"], live["fileGeneration"]})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func siteSource(ctx context.Context, s models.Server, p models.Project) (models.Resource, error) {
	unavailable := errors.New("Refresh inventory and verify the site owner, active release and persistent storage.")
	if p.ServerID != s.ID || !regexp.MustCompile("^[a-z_][a-z_0-9-]*$").MatchString(p.Owner) || p.Owner == "root" || !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9.-]*$").MatchString(p.Domain) || path.Clean(p.Root) != p.Root || !(strings.HasPrefix(p.Root, "/home/"+p.Owner+"/") || p.Root == "/var/www/"+p.Owner+"/"+p.Owner) {
		return nil, unavailable
	}
	row, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).WhereEq("kind", "projects").First(ctx)
	if err != nil || row.Issue != "" || row.CheckedAt == nil || time.Since(*row.CheckedAt) > 15*time.Minute || row.CheckedAt.After(time.Now()) {
		return nil, unavailable
	}
	for _, v := range row.Items.V {
		if v["fileGeneration"] != "" && (p.Kind == "Laravel PHP" || p.Kind == "Laravel Go") && v["root"] == p.Root && v["owner"] == p.Owner && v["type"] == p.Kind && v["revision"] != "" && v["current"] == p.Settings.V["current"] && path.Dir(v["current"]) == p.Root+"/releases" && v["storagePresent"] == "yes" {
			isolated := ""
			if schema := p.Settings.V["rebuildSchema"]; schema != "" {
				if !regexp.MustCompile("^hbnew[0-9a-f]{16}$").MatchString(schema) || schema != p.Settings.V["runtimeSchema"] || v["storage"] != p.Root+"/storage-"+schema {
					return nil, unavailable
				}
				isolated = "storage-" + schema
			}
			return models.Resource{"isolatedStorage": isolated, "generation": v["fileGeneration"], "root": p.Root, "owner": p.Owner, "current": v["current"], "environment": v["environment"], "storage": v["storage"], "kind": p.Kind, "domain": p.Domain, "binding": SiteBinding(s, p, v)}, nil
		}
	}
	return nil, unavailable
}

func (admin *AdminSession) captureSite(ctx context.Context, s models.Server, t RestoreTarget) (LocalBackup, error) {
	var empty LocalBackup
	if t.Source == nil || t.Engine == "static" {
		return empty, errors.New("No eligible site layout.")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return empty, err
	}
	name := fmt.Sprintf("%s-project-%d-sitefiles-%s.tar.gz.age", time.Now().UTC().Format("20060102T150405Z"), t.ID, rand.Text()[:10])
	source, _ := json.Marshal(t.Source)
	args, _ := json.Marshal([]string{"/usr/sbin/runuser", "-u", t.Source["owner"], "--", "/usr/bin/python3", "-IB", "-c", siteFilesScript, string(source)})
	code := []byte(localExport + "\nstream(" + string(args) + ")\n")
	err = saveEncrypted(home, s.ID, name, func(w io.Writer) error {
		_, e := admin.Run(ctx, s, code, func(line string, ask, hidden bool) ([]byte, error) {
			if ask || hidden {
				return nil, errors.New("Unexpected prompt.")
			}
			raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(line))
			if err != nil {
				return nil, err
			}
			defer clear(raw)
			_, err = w.Write(raw)
			return nil, err
		})
		return e
	})
	if err != nil {
		return empty, err
	}
	files, err := LocalBackups(s.ID)
	if err == nil {
		for _, f := range files {
			if f.File == name {
				return f, nil
			}
		}
	}
	return empty, errors.New("Check the encrypted file archive on this Mac.")
}
