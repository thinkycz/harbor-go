package services

import (
	"app/models"
	"app/ops"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"go.laravel.com/model"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed go_release.py
var goReleaseBody string

var goReleaseScript = ops.EnrollmentScript + ops.DeploymentMonitoring + ops.Retention + "\n" + goReleaseBody

// Only send committed source. The remote host never receives a repository credential.
func GoRelease(ctx context.Context, c Connection, owner, domain, revision, mode string) error {
	return goRelease(ctx, c, owner, domain, revision, mode, nil, models.Server{}, "", "", nil)
}

func checkout(p models.Project) string {
	if v := p.Settings.V["checkout"]; v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Developer", strings.TrimSuffix(filepath.Base(p.Repo), ".git"))
}
func CheckoutRevision(ctx context.Context, p models.Project) (string, error) {
	dir := checkout(p)
	if !filepath.IsAbs(dir) || strings.HasPrefix(p.Branch, "-") {
		return "", errors.New("Choose a local Git checkout under Deployments.")
	}
	git := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		b, e := cmd.Output()
		if e != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	ref := "refs/heads/" + p.Branch
	rev := git("rev-parse", "HEAD")
	if !regexp.MustCompile("^[a-f0-9]{40}$").MatchString(rev) || git("remote", "get-url", "origin") != p.Repo || git("ls-remote", "origin", ref) != rev+"\t"+ref {
		return "", errors.New("Verify the local checkout and push the configured branch before deploying.")
	}
	if p.ID > 0 {
		s, err := model.Find[models.Server](ctx, p.ServerID)
		if err != nil {
			return "", err
		}
		if err = models.RecordPublished(ctx, s, p, rev); err != nil {
			return "", err
		}
	}
	return rev, nil
}
func (a *AdminSession) Release(ctx context.Context, s models.Server, p models.Project, revision, target string, initial bool) (string, error) {
	if a.Status(s) == "locked" {
		return "", ErrLocked
	}
	mode := "deploy"
	if target != "" {
		mode = "rollback"
	} else if initial {
		mode = "provision"
	}

	var output string

	err := goRelease(ctx, Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}, p.Owner, p.Domain, revision, mode, a, s, checkout(p), target, &output)
	return output, err
}

func goRelease(ctx context.Context, c Connection, owner, domain, revision, mode string, session *AdminSession, s models.Server, dir, target string, output *string) error {
	args, err := sshOptions(ctx, c, os.Getenv("HARBOR_SSH_CONFIG"))
	if err != nil {
		return err
	}
	path, digest := "", ""
	if mode == "deploy" || mode == "provision" {
		cmd := exec.CommandContext(ctx, "git", "archive", "--format=tar.gz", revision)
		cmd.Dir = dir
		archive, err := cmd.Output()
		if err != nil {
			return err
		}
		path = "/tmp/harbor-" + rand.Text()
		digest = fmt.Sprintf("%x", sha256.Sum256(archive))
		run := func(command string, input []byte) error {
			cmd := exec.CommandContext(ctx, "ssh", append(args, "--", c.Host, command)...)
			cmd.Stdin = bytes.NewReader(input)
			cmd.Stderr = os.Stderr
			return cmd.Run()
		}
		Stage(ctx, "Uploading the pinned Go release")
		if err := run("umask 077; set -C; cat > "+path, archive); err != nil {
			return err
		}
		defer run("rm -f -- "+path, nil)
	}
	code := base64.StdEncoding.EncodeToString([]byte(goReleaseScript))
	params := hex.EncodeToString([]byte(strings.Join([]string{owner, domain, revision, mode, path, digest}, "|")))
	if session != nil {
		program := fmt.Sprintf("import sys\nsys.argv=['harbor','%s']\nexpected_target=%q\n%s", params, target, goReleaseScript)
		Stage(ctx, "Preparing Go services and verifying the HTTPS handoff")
		var lines strings.Builder
		labels := map[string]string{"Harbor: dependencies": "Checking build tools", "Harbor: assets": "Installing dependencies and building assets", "Harbor: compile": "Compiling the Go application", "Harbor: schema": "Checking for migration changes", "Harbor: services": "Preparing application services", "Harbor: handoff": "Switching traffic and draining old connections", "Overlapping web handoff verified": "Traffic switch verified"}
		_, e := session.Run(ctx, s, []byte(program), func(line string, ask, hidden bool) ([]byte, error) {
			if ask || hidden || lines.Len()+len(line) > 2<<20 {
				return nil, ErrSessionLost
			}
			if label := labels[strings.TrimSpace(line)]; label != "" {
				Stage(ctx, label)
			}
			lines.WriteString(line)
			return nil, nil
		})
		if e == nil {
			*output = lines.String()
		}
		return e
	}
	report := &auditOutput{}
	err = interactive(ctx, c, 40*time.Minute, `cd / && exec sudo -k -- /usr/bin/python3 -IB -c 'import base64;exec(base64.b64decode("`+code+`"))' `+params, report)
	if err != nil && regexp.MustCompile("^[a-z_]+ line [0-9]+ exit [0-9]+$").MatchString(strings.TrimSpace(report.data.String())) {
		return fmt.Errorf("%s: %w", strings.TrimSpace(report.data.String()), err)
	}
	return err
}
