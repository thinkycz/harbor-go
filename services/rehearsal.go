package services

import (
	"app/ops"
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"filippo.io/age"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed rehearsal.py
var rehearsal string

var errLedgerMismatch = errors.New("Migration history mismatch on the restored backup. Compare the full ledger with deployed files and database/harbor-legacy-migrations.json. Review missing, duplicate or unrecognized entries. Do not edit the database. Live data was unchanged.")
var errSchemaRehearsal = errors.New("Migration rehearsal failed. Compare columns, indexes and the Laravel ledger for partially applied changes. The backup was kept and live data was unchanged.")

type treeDigest struct{}
type backupContext struct{}
type deploymentInfo struct {
	Operation int64
	Manifest  string
}

func DeploymentBackup(ctx context.Context, id int64, manifest string) context.Context {
	return context.WithValue(ctx, backupContext{}, deploymentInfo{id, manifest})
}

func rehearseBackup(ctx context.Context, home string, server int64, name, manifest string) error {
	return restoreSnapshot(ctx, home, server, name, manifest, "mysql", "", nil)
}
func restoreSnapshot(ctx context.Context, home string, server int64, name, manifest, engine, destination string, password []byte) error {
	Stage(ctx, "Verify snapshot and open the encrypted stream")
	if manifest == "" {
		manifest = "null"
	}
	key, err := os.ReadFile(recoveryPath(home, name))
	if err != nil {
		return err
	}
	defer clear(key)
	id, err := age.ParseX25519Identity(strings.TrimSpace(string(key)))
	if err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(backupDir(home, server), name))
	if err != nil {
		return err
	}
	defer f.Close()
	dec, err := age.Decrypt(f, id)
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		return err
	}
	defer gz.Close()
	if err = ctx.Err(); err != nil {
		return err
	}
	// Let the isolated daemon shut down and detach the image even on cancellation.
	cmd := exec.Command("/usr/bin/python3", "-IB", "-c", ops.Migrations+"\n"+rehearsal, manifest, engine, destination)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=/var/empty", "LC_ALL=en_US.UTF-8"}
	cmd.Stdin = gz
	if dst, ok := ctx.Value(treeDigest{}).(*bytes.Buffer); ok && (engine == "static" || engine == "site") {
		cmd.Stdout = dst
	}
	if destination != "" {
		if len(password) < 12 || len(password) > 512 {
			return errors.New("Choose a passphrase between 12 and 512 bytes.")
		}
		r, w, e := os.Pipe()
		if e != nil {
			return e
		}
		defer r.Close()
		_, e = w.Write(password)
		w.Close()
		if e != nil {
			return e
		}
		cmd.ExtraFiles = []*os.File{r}
	}
	Stage(ctx, "Testing restore in isolation on this Mac")
	if err = cmd.Run(); err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 43 {
			return errLedgerMismatch
		}
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 42 {
			return errSchemaRehearsal
		}
		return err
	}
	Stage(ctx, "Verify the complete archive and checksum")
	if n, err := io.Copy(io.Discard, gz); err != nil || n != 0 {
		return errors.New("incomplete restore")
	}
	return ctx.Err()
}
