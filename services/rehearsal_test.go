package services

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationRestore(t *testing.T) {
	if os.Getenv("HARBOR_TEST_RESTORE") != "1" {
		t.Skip("requires local MySQL 8 and an encrypted disposable image")
	}
	home := t.TempDir()
	const name = "sample.sql.gz.age"
	err := saveEncrypted(home, 1, name, func(w io.Writer) error {
		z := gzip.NewWriter(w)
		if _, err := io.WriteString(z, "CREATE TABLE migrations(migration VARCHAR(255),batch INT); INSERT INTO migrations VALUES ('base',1); CREATE TABLE sales(id INT PRIMARY KEY); INSERT INTO sales VALUES (1);"); err != nil {
			return err
		}
		return z.Close()
	})
	if err != nil {
		t.Fatal(err)
	}
	plan := fmt.Sprintf(`{"ledger":"%x","files":[{"name":"2026_12_14_000001_add_field","blocks":[{"op":"table","table":"sales","parts":["$table->string('notes')->nullable()"]}]}]}`, sha256.Sum256([]byte("base")))
	if err := rehearseBackup(t.Context(), home, 1, name, plan); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreEngines(t *testing.T) {
	if os.Getenv("HARBOR_TEST_RESTORE") != "1" {
		t.Skip("requires local PostgreSQL and encrypted disk images")
	}
	for _, engine := range []string{"postgres", "static"} {
		t.Run(engine, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			name := "20261214T130000Z-project-7-fixture-sample.sql.gz.age"
			if engine == "static" {
				name = "20261214T130000Z-project-7-fixture-sample.tar.gz.age"
			}
			err := saveEncrypted(home, 1, name, func(w io.Writer) error {
				z := gzip.NewWriter(w)
				if engine == "postgres" {
					_, err := io.WriteString(z, "\\restrict abc123\nCREATE TABLE notes (id INT);\nCOPY notes (id) FROM stdin;\n1\n\\.\nSELECT 1 / CASE WHEN count(*) = 1 AND sum(id) = 1 THEN 1 ELSE 0 END FROM notes;\n\\unrestrict abc123\n")
					if err != nil {
						return err
					}
				} else {
					tw := tar.NewWriter(z)
					if err := tw.WriteHeader(&tar.Header{Name: "index.html", Size: 2, Mode: 0600}); err != nil {
						return err
					}
					if _, err := tw.Write([]byte("ok")); err != nil {
						return err
					}
					if err := tw.Close(); err != nil {
						return err
					}
				}
				return z.Close()
			})
			if err != nil {
				t.Fatal(err)
			}
			files, e := LocalBackups(1)
			if e != nil || len(files) != 1 {
				t.Fatal(files, e)
			}
			if Reverify(t.Context(), 1, files[0], 8, engine) == nil {
				t.Fatal("cross-project restore")
			}
			if e = Reverify(t.Context(), 1, files[0], 7, engine); e != nil {
				t.Fatal(e)
			}
			rows, e := LocalBackups(1)
			if e != nil || len(rows) != 1 || rows[0].Verified == "" || rows[0].Project != 7 || rows[0].RestoreMS <= 0 {
				t.Fatal(rows, e)
			}
			if engine == "static" && len(rows[0].StaticTree) != 64 {
				t.Fatal("missing reconstructed tree digest")
			}
			dest := filepath.Join(home, "copy.sparseimage")
			if err := restoreSnapshot(t.Context(), home, 1, name, "", engine, dest, []byte("test-only-passphrase")); err != nil {
				t.Fatal(err)
			}
			if st, err := os.Stat(dest); err != nil || st.Size() == 0 {
				t.Fatal("missing recovery image")
			}
			path := filepath.Join(backupDir(home, 1), name)
			if err := os.Truncate(path, rows[0].Size/2); err != nil {
				t.Fatal(err)
			}
			damaged, err := LocalBackups(1)
			if err != nil || len(damaged) != 1 || damaged[0].Verified != "" {
				t.Fatal("changed snapshot kept verification", err)
			}
			if Reverify(t.Context(), 1, damaged[0], 7, engine) == nil {
				t.Fatal("accepted truncated encrypted snapshot")
			}
			failed, err := LocalBackups(1)
			if err != nil || len(failed) != 1 || !failed[0].Failed || failed[0].Verified != "" {
				t.Fatal("lost failed restore outcome", err)
			}
		})
	}
}

func TestPartialMigrationStopsRestore(t *testing.T) {
	if os.Getenv("HARBOR_TEST_RESTORE") != "1" {
		t.Skip("requires local MySQL 8 and an encrypted disposable image")
	}
	home := t.TempDir()
	const name = "partial.sql.gz.age"
	err := saveEncrypted(home, 1, name, func(w io.Writer) error {
		z := gzip.NewWriter(w)
		if _, err := io.WriteString(z, "CREATE TABLE migrations(migration VARCHAR(255),batch INT); INSERT INTO migrations VALUES ('base',1); CREATE TABLE sales(id INT PRIMARY KEY,notes TEXT);"); err != nil {
			return err
		}
		return z.Close()
	})
	if err != nil {
		t.Fatal(err)
	}
	plan := fmt.Sprintf(`{"ledger":"%x","files":[{"name":"2026_12_14_000001_add_field","blocks":[{"op":"table","table":"sales","parts":["$table->string('notes')->nullable()"]}]}]}`, sha256.Sum256([]byte("base")))
	if err := rehearseBackup(t.Context(), home, 1, name, plan); err != errSchemaRehearsal {
		t.Fatal("did not detect partial migration", err)
	}
}

func TestLegacyLedgerRestore(t *testing.T) {
	if os.Getenv("HARBOR_TEST_RESTORE") != "1" {
		t.Skip("requires local MySQL 8 and an encrypted disposable image")
	}
	home := t.TempDir()
	const name = "legacy.sql.gz.age"
	entries := make([]string, 49)
	for i := range entries {
		entries[i] = fmt.Sprintf("2020_01_01_%06d_prior", i)
	}
	err := saveEncrypted(home, 1, name, func(w io.Writer) error {
		z := gzip.NewWriter(w)
		if _, err := io.WriteString(z, "CREATE TABLE migrations(migration VARCHAR(255),batch INT);CREATE TABLE users(id BIGINT UNSIGNED PRIMARY KEY);INSERT INTO migrations VALUES ('"+strings.Join(entries, "',1),('")+"',1);"); err != nil {
			return err
		}
		return z.Close()
	})
	if err != nil {
		t.Fatal(err)
	}
	plan := fmt.Sprintf(`{"ledger":"%x","files":[{"name":"2026_12_14_000001_create_database_tokens_table","blocks":[{"op":"create","table":"database_tokens","parts":["$table->id()","$table->char('hash', 64)","$table->foreignId('user_id')->constrained('users')","$table->timestamps()"]}]}]}`, sha256.Sum256([]byte(strings.Join(entries, "\n"))))
	if err := rehearseBackup(t.Context(), home, 1, name, plan); err != nil {
		t.Fatal(err)
	}
}
