package services

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalBackup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	name := "one.sql.gz.age"
	write := func(w io.Writer) error {
		z := gzip.NewWriter(w)
		if _, err := io.WriteString(z, "private fixture"); err != nil {
			return err
		}
		return z.Close()
	}
	if err := saveEncrypted(home, 1, name, write); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(backupDir(home, 1), name))
	if err != nil || bytes.Contains(raw, []byte("private fixture")) || !bytes.HasPrefix(raw, []byte("age-encryption.org/")) {
		t.Fatal("expected encrypted archive")
	}
	if saveEncrypted(home, 1, name, write) == nil {
		t.Fatal("overwritten")
	}
	for _, stream := range []func(io.Writer) error{func(io.Writer) error { return errors.New("interrupted") }, func(w io.Writer) error { _, err := w.Write(raw); return err }} {
		if saveEncrypted(home, 1, "bad.sql.gz.age", stream) == nil {
			t.Fatal("invalid archive")
		}
	}
	list, err := LocalBackups(1)
	if err != nil || len(list) != 1 || !list[0].Key {
		t.Fatal(list, err)
	}
	other, err := LocalBackups(2)
	if err != nil || len(other) != 0 {
		t.Fatal("wrong server")
	}
}

func TestScopedRetention(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, ".Trash"), 0700); err != nil {
		t.Fatal(err)
	}
	dir := backupDir(home, 1)
	var names []string
	for i := 1; i <= 7; i++ {
		name := fmt.Sprintf("20261214T00000%dZ-project-1-demo-random.sql.gz.age", i)
		names = append(names, name)
		err := saveEncrypted(home, 1, name, func(w io.Writer) error {
			z := gzip.NewWriter(w)
			if _, err := io.WriteString(z, "fixture"); err != nil {
				return err
			}
			return z.Close()
		})
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			continue
		}
		r := BackupReceipt{Project: 1, Engine: "mysql", Operation: int64(i)}
		if i == 3 {
			r.Operation = 0
		}
		if i == 4 {
			r.Project = 2
		}
		if err = rememberBackup(dir, name, r); err != nil {
			t.Fatal(err)
		}
	}
	pruneSnapshots(home, 1, 1, names[6])
	if _, err := os.Stat(filepath.Join(dir, names[0])); err != nil {
		t.Fatal("unexpected pruning without policy")
	}
	if err := publishMetadata(dir, ".retention", []byte("3")); err != nil {
		t.Fatal(err)
	}
	pruneSnapshots(home, 1, 1, names[6])
	rows, err := LocalBackups(1)
	if err != nil || len(rows) != 6 || rows[0].Operation != 7 {
		t.Fatal(rows, err)
	}
	for _, name := range names[1:] {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".Trash", "Harbor-1-"+names[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(recoveryPath(home, names[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreCopy(t.Context(), 1, "fixture", "../"+names[0], "mysql"); err == nil {
		t.Fatal("path traversal")
	}
}

func TestFirstBackupAndMissingKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if warning := BackupWarning(1); warning != "" {
		t.Fatal(warning)
	}
	dir := backupDir(home, 1)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := "20261214T120000Z-project-1-demo-abc.sql.gz.age"
	if err := os.WriteFile(filepath.Join(dir, file), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := LocalBackups(1)
	if err != nil || len(rows) != 1 || rows[0].Key {
		t.Fatal(rows, err)
	}
	if _, err := RestoreCopy(t.Context(), 1, "fixture", file, "mysql"); err == nil || err.Error() != "Check the backup and its recovery key on this Mac." {
		t.Fatal(err)
	}
}

func TestPartialAndUnreadableRecoveryKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := backupDir(home, 1)
	for _, p := range []string{dir, filepath.Join(home, ".harbor-recovery")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	file := "demo.sql.gz.age"
	part := filepath.Join(dir, ".partial-test")
	for _, p := range []string{part, filepath.Join(dir, file), recoveryPath(home, file)} {
		if err := os.WriteFile(p, []byte("broken"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rows, e := LocalBackups(1)
	if e != nil || len(rows) != 1 || rows[0].Key || BackupWarning(1) != "" {
		t.Fatal(rows, e)
	}
	old := time.Now().Add(-25 * time.Hour)
	if os.Chtimes(part, old, old) != nil || BackupWarning(1) == "" {
		t.Fatal("missing abandoned export")
	}
	if _, err := os.Stat(part); err != nil {
		t.Fatal(err)
	}
}
