package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type BackupReceipt struct {
	Site       *SiteProof `json:"site,omitempty"`
	Failed     bool       `json:"failed,omitempty"`
	StaticTree string     `json:"staticTree,omitempty"`
	RestoreMS  int64      `json:"restoreMs,omitempty"`
	Engine     string     `json:"engine"`
	Project    int64      `json:"project"`
	Operation  int64      `json:"operation"`
	Verified   string     `json:"verified"`
	Modified   int64      `json:"modified"`
	Bytes      int64      `json:"bytes"`
}

var siteName = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-project-[0-9]+-sitefiles-[A-Za-z0-9]+\.tar\.gz\.age$`)
var snapshotPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-project-([0-9]+)-[a-zA-Z0-9_]+-[A-Za-z0-9]+\.(sql|tar)\.gz\.age$`)
var backupMu sync.Mutex

func readReceipt(dir string, row LocalBackup) BackupReceipt {
	var result BackupReceipt
	raw, err := os.ReadFile(filepath.Join(dir, row.File+".receipt"))
	if err != nil || json.Unmarshal(raw, &result) != nil || result.Modified != row.Created.UnixNano() || result.Bytes != row.Size {
		return BackupReceipt{}
	}
	return result
}
func rememberBackup(dir, name string, r BackupReceipt) error {
	stat, err := os.Lstat(filepath.Join(dir, name))
	if err != nil || !stat.Mode().IsRegular() {
		return errors.New("missing snapshot")
	}
	if !r.Failed {
		r.Verified = time.Now().UTC().Format(time.RFC3339)
	}
	r.Modified = stat.ModTime().UnixNano()
	r.Bytes = stat.Size()
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return publishMetadata(dir, name+".receipt", raw)
}
func publishMetadata(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".history-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
func verifyLocal(ctx context.Context, home string, server int64, name, engine string, project int64, info deploymentInfo) error {
	if info.Manifest != "" && engine != "mysql" {
		return errors.New("wrong database engine")
	}
	start := time.Now()
	var digest bytes.Buffer
	if err := restoreSnapshot(context.WithValue(ctx, treeDigest{}, &digest), home, server, name, info.Manifest, engine, "", nil); err != nil {
		return err
	}
	backupMu.Lock()
	defer backupMu.Unlock()
	if err := rememberBackup(backupDir(home, server), name, BackupReceipt{StaticTree: strings.TrimSpace(digest.String()), Project: project, Engine: engine, Operation: info.Operation, RestoreMS: time.Since(start).Milliseconds()}); err != nil {
		return err
	}
	if info.Operation > 0 {
		pruneSnapshots(home, server, project, name)
	}
	return nil
}
func BackupRetention(server int64) int {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0
	}
	raw, _ := os.ReadFile(filepath.Join(backupDir(home, server), ".retention"))
	count, _ := strconv.Atoi(string(raw))
	if count == 3 || count == 7 || count == 14 || count == 30 {
		return count
	}
	return 0
}
func SetBackupRetention(ctx context.Context, server int64, label string, count int) error {
	if count != 0 && count != 3 && count != 7 && count != 14 && count != 30 {
		return errors.New("Choose a retention option.")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := backupDir(home, server)
	if _, err := os.Stat(dir); err != nil {
		return errors.New("Save a backup before changing retention.")
	}
	message := "Keep all local backups."
	if count > 0 {
		message = fmt.Sprintf("After each verified deployment backup, keep the latest %d verified deployment backups per website. Move older encrypted files to Trash. Keep manual backups and all recovery keys.", count)
	}
	if _, err = ReviewServer(ctx, server, "Backup retention · "+label, message, "approve"); err != nil {
		return errors.New("Retention unchanged.")
	}
	backupMu.Lock()
	defer backupMu.Unlock()
	return publishMetadata(dir, ".retention", []byte(strconv.Itoa(count)))
}
func pruneSnapshots(home string, server, project int64, newest string) {
	limit := BackupRetention(server)
	if limit == 0 {
		return
	}
	rows, err := LocalBackups(server)
	if err != nil {
		return
	}
	dir := backupDir(home, server)
	keep := 1
	for _, row := range rows {
		if row.Project != project || row.Operation <= 0 || !row.Key || row.Verified == "" || row.File == newest || !snapshotPattern.MatchString(row.File) {
			continue
		}
		if keep < limit {
			keep++
			continue
		}
		src := filepath.Join(dir, row.File)
		dst := filepath.Join(home, ".Trash", "Harbor-"+strconv.FormatInt(server, 10)+"-"+row.File)
		if os.Link(src, dst) != nil || os.Remove(src) != nil {
			Notify("Older backups kept. Check Trash access and free space on this Mac.")
			return
		}
		os.Remove(src + ".receipt")
	}
}

func RestoreCopy(ctx context.Context, server int64, label, name, engine string) (string, error) {
	match := snapshotPattern.FindStringSubmatch(name)
	if match == nil {
		return "", errors.New("Select a Harbor backup.")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	rows, err := LocalBackups(server)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if row.File != name || !row.Key {
			continue
		}
		if row.Engine != "" {
			engine = row.Engine
		}
		if row.SiteFiles {
			engine = "site"
		} else if match[2] == "tar" {
			engine = "static"
		} else if engine != "mysql" && engine != "postgres" {
			return "", errors.New("Choose the original database engine.")
		}
		if _, err := ReviewServer(ctx, server, "Restore a private copy · "+label, name+"\nRestore "+engine+" on this Mac to a new encrypted disk image. Production stays unchanged. Keep your new image passphrase separately.", "approve"); err != nil {
			return "", errors.New("Restore cancelled.")
		}
		password, err := ReviewServer(ctx, server, "Protect the restored copy", "New passphrase for the encrypted image, 12–512 bytes. Harbor will not store it.", "secret")
		defer clear(password)
		if err != nil || len(password) < 12 || len(password) > 512 {
			return "", errors.New("Restore cancelled or passphrase outside 12–512 bytes.")
		}
		dir := backupDir(home, server)
		dest, err := os.MkdirTemp(dir, "Restored-")
		if err != nil {
			return "", err
		}
		out := filepath.Join(dest, "Recovery.sparseimage")
		if err = restoreSnapshot(ctx, home, server, name, "", engine, out, password); err != nil {
			os.Remove(out)
			os.Remove(dest)
			return "", errors.New("Restore failed. Check the recovery key, available disk space and database engine.")
		}
		receipt := row.BackupReceipt
		receipt.Failed = false
		receipt.Engine = engine
		receipt.Project, _ = strconv.ParseInt(match[1], 10, 64)
		_ = rememberBackup(dir, name, receipt)
		return out, nil
	}
	return "", errors.New("Check the backup and its recovery key on this Mac.")
}

// Reverify uses the isolated restore path without publishing an image or pruning snapshots.
func Reverify(ctx context.Context, server int64, row LocalBackup, project int64, engine string) error {
	m := snapshotPattern.FindStringSubmatch(row.File)
	if project <= 0 || m == nil || m[1] != strconv.FormatInt(project, 10) || !row.Key || (m[2] == "tar") != (engine == "static") || engine != "static" && engine != "postgres" && engine != "mysql" {
		return errors.New("verify snapshot mapping and recovery key")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := backupDir(home, server)
	path := filepath.Join(dir, row.File)
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || !before.ModTime().Equal(row.Created) || before.Size() != row.Size {
		return errors.New("snapshot changed")
	}
	Stage(ctx, "Restoring the encrypted snapshot in isolation")
	start := time.Now()
	var digest bytes.Buffer
	if siteName.MatchString(row.File) {
		engine = "site"
	}
	err = restoreSnapshot(context.WithValue(ctx, treeDigest{}, &digest), home, server, row.File, "", engine, "", nil)
	backupMu.Lock()
	defer backupMu.Unlock()
	after, e := os.Lstat(path)
	if e != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) || before.Size() != after.Size() {
		return errors.New("snapshot changed during verification")
	}
	if err != nil {
		if e := rememberBackup(dir, row.File, BackupReceipt{Project: project, Operation: row.Operation, Engine: engine, Failed: true}); e != nil {
			_ = os.Remove(path + ".receipt")
			return e
		}
		return err
	}
	if engine == "site" {
		var proof SiteProof
		if json.Unmarshal(digest.Bytes(), &proof) != nil || len(proof.Binding) != 64 || !proof.Entry {
			return errors.New("Invalid reconstruction result.")
		}
		return rememberBackup(dir, row.File, BackupReceipt{Site: &proof, Project: project, Engine: engine, RestoreMS: time.Since(start).Milliseconds()})
	}
	return rememberBackup(dir, row.File, BackupReceipt{StaticTree: strings.TrimSpace(digest.String()), Project: project, Operation: row.Operation, Engine: engine, RestoreMS: time.Since(start).Milliseconds()})
}
func SnapshotProject(row LocalBackup) int64 {
	m := snapshotPattern.FindStringSubmatch(row.File)
	if m == nil {
		return 0
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	return id
}
