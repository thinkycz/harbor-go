package services

import (
	"app/models"
	"compress/gzip"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
)

//go:embed provision_database.py
var provisionDatabase string

//go:embed local_backup.py
var localExport string

type LocalBackup struct {
	SiteFiles bool `json:"siteFiles,omitempty"`
	BackupReceipt
	File    string    `json:"file"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
	Key     bool      `json:"key"`
}

func backupDir(home string, server int64) string {
	return filepath.Join(home, "Harbor Backups", "server-"+strconv.FormatInt(server, 10))
}
func recoveryPath(home, name string) string {
	return filepath.Join(home, ".harbor-recovery", name+".key")
}
func LocalBackups(server int64) ([]LocalBackup, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := backupDir(home, server)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	list := []LocalBackup{}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if !strings.HasSuffix(e.Name(), ".gz.age") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		path := recoveryPath(home, e.Name())
		key, err := os.Lstat(path)
		available := false
		if err == nil && key.Mode().IsRegular() && key.Size() < 1024 {
			if raw, e := os.ReadFile(path); e == nil {
				_, parseErr := age.ParseX25519Identity(strings.TrimSpace(string(raw)))
				clear(raw)
				available = parseErr == nil
			}
		}
		row := LocalBackup{SiteFiles: siteName.MatchString(e.Name()), File: e.Name(), Size: info.Size(), Created: info.ModTime(), Key: available}
		row.BackupReceipt = readReceipt(dir, row)
		list = append(list, row)
	}
	return list, nil
}

func releaseArchive(p models.Project) bool {
	return p.Kind == "Static site" || p.Kind == "Next.js" || p.Kind == "Laravel Go" && p.Settings.V["interactive"] != "postgres"
}
func BackupReview(ctx context.Context, s models.Server, p models.Project) (models.ProjectReview, error) {
	if p.ServerID == s.ID && p.ID > 0 {
		if releaseArchive(p) {
			return models.ProjectReview{DatabaseName: "release"}, nil
		}
		if p.Settings.V["interactive"] == "postgres" && regexp.MustCompile("^[a-z][a-z0-9_]{1,25}$").MatchString(p.Owner) {
			return models.ProjectReview{DatabaseName: p.Owner}, nil
		}
	}
	r, err := models.LatestReview(ctx, p, "database")
	if err != nil || ProvisionedMySQL(p) && !MatchesDatabase(s, p, r) || s.ID != p.ServerID || p.Kind != "Laravel PHP" || r.State != "verified" || r.Scope != models.ReviewScope(s, p) || !regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,63}$").MatchString(r.DatabaseName) {
		return r, errors.New("Verify the site's isolated MySQL account in Harbor first.")
	}
	return r, nil
}
func SaveBackup(ctx context.Context, s models.Server, p models.Project, reviewID int64) (string, error) {
	r, err := BackupReview(ctx, s, p)
	if err != nil || r.ID != reviewID {
		return "", errors.New("Database review changed. Refresh and retry.")
	}
	admin := From(ctx).Administrator
	if admin.Status(s) != "unlocked" {
		return "", ErrLocked
	}
	fn, format, params := "export", "sql", []string{r.DatabaseName, r.Runtime, p.Root}
	if releaseArchive(p) {
		fn, format, params = "static", "tar", []string{p.Owner, p.Root, p.Settings.V["current"], p.Kind, p.Settings.V["sqlite"]}
	} else if p.Settings.V["interactive"] == "postgres" {
		fn, params = "postgres", []string{p.Owner, p.Domain}
	}
	if ProvisionedMySQL(p) {
		params = append(params, p.Settings.V["provision"], p.Settings.V["current"], p.Domain, p.Repo, p.Branch, p.Settings.V["php"])
	}
	args, _ := json.Marshal(params)
	code := []byte(provisionDatabase + "\n" + localExport + "\n" + fn + "(*" + string(args) + ")\n")
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-project-%d-%s-%s.%s.gz.age", time.Now().UTC().Format("20060102T150405Z"), p.ID, r.DatabaseName, rand.Text()[:10], format)
	Stage(ctx, "Preparing encrypted backup · "+p.Domain)
	var received int64
	err = saveEncrypted(home, s.ID, name, func(w io.Writer) error {
		_, e := admin.Run(ctx, s, code, func(line string, ask, hidden bool) ([]byte, error) {
			if ask || hidden {
				return nil, errors.New("unexpected prompt")
			}
			raw, e := base64.StdEncoding.DecodeString(strings.TrimSpace(line))
			if e != nil {
				return nil, e
			}
			before := received
			received += int64(len(raw))
			if before == 0 || before>>22 != received>>22 {
				Transfer(ctx, received)
			}
			_, e = w.Write(raw)
			return nil, e
		})
		return e
	})
	if err != nil {
		return "", errors.New("Backup failed. Check administrator access, the project mapping and space on this Mac. No new snapshot was published.")
	}
	info, _ := ctx.Value(backupContext{}).(deploymentInfo)
	engine := "mysql"
	if fn != "export" {
		engine = fn
	}
	Stage(ctx, "Testing restore in an isolated local environment")
	if err = verifyLocal(ctx, home, s.ID, name, engine, p.ID, info); err != nil {
		if errors.Is(err, errSchemaRehearsal) || errors.Is(err, errLedgerMismatch) {
			return "", err
		}
		return "", errors.New("Backup kept. Restore test failed. Check free space, local database tools and migration history before retrying.")
	}
	return name, nil
}
func saveEncrypted(home string, server int64, name string, stream func(io.Writer) error) error {
	dir := backupDir(home, server)
	key := recoveryPath(home, name)
	for _, path := range []string{filepath.Dir(dir), dir, filepath.Dir(key)} {
		if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		fi, err := os.Lstat(path)
		if err != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 {
			return errors.New("private directory required")
		}
	}
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		return err
	}
	k, err := os.OpenFile(key, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			os.Remove(key)
		}
	}()
	_, err = fmt.Fprintln(k, identity.String())
	if err == nil {
		err = k.Sync()
	}
	if e := k.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".partial-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	enc, err := age.Encrypt(tmp, identity.Recipient())
	if err != nil {
		return err
	}
	if err = stream(enc); err != nil {
		return err
	}
	if err = enc.Close(); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if _, err = tmp.Seek(0, 0); err != nil {
		return err
	}
	stored, err := os.ReadFile(key)
	if err != nil {
		return err
	}
	id, err := age.ParseX25519Identity(strings.TrimSpace(string(stored)))
	if err != nil {
		return err
	}
	dec, err := age.Decrypt(tmp, id)
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		return err
	}
	defer gz.Close()
	if n, e := io.Copy(io.Discard, gz); e != nil || n == 0 {
		return errors.New("invalid or empty backup")
	}
	if err = os.Link(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	published = true
	return nil
}

func BeforeDeployment(ctx context.Context, s models.Server, p models.Project) error {
	r, err := BackupReview(ctx, s, p)
	if err != nil {
		return err
	}
	_, err = SaveBackup(ctx, s, p, r.ID)
	if errors.Is(err, ErrLocked) {
		return errors.New("Unlock sudo in Harbor before deploying to save the local backup.")
	}
	return err
}

// StopScheduledBackup affects only Harbor's own PostgreSQL backup timer.
func StopScheduledBackup(ctx context.Context, s models.Server, p models.Project) error {
	if p.ServerID != s.ID || p.Settings.V["interactive"] != "postgres" || !regexp.MustCompile("^[a-z][a-z0-9_]{1,25}$").MatchString(p.Owner) {
		return errors.New("invalid PostgreSQL project")
	}
	args, _ := json.Marshal([]string{p.Owner, p.Domain})
	_, err := From(ctx).Administrator.Run(ctx, s, []byte(localExport+"\nstop_timer(*"+string(args)+")\n"), nil)
	return err
}

// An interrupted export may still be open. Do not remove any partial files.
func BackupWarning(server int64) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Check your home folder and storage access."
	}
	dir := backupDir(home, server)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		return "Harbor could not read the backup folder. Check storage and folder access."
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".partial-") {
			continue
		}
		info, e := entry.Info()
		if e == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > 24*time.Hour {
			return "An unfinished export is over a day old. Check Activity and verify a replacement before manually removing any partial file."
		}
	}
	return ""
}
