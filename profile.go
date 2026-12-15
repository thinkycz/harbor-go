package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Production packaging must explicitly opt in. Ordinary builds are lab-only.
var distribution = "lab"

func runtimeDirectory(config string) (string, error) {
	dir := os.Getenv("HARBOR_DATA_DIR")
	if distribution == "production" && os.Getenv("HARBOR_MODE") != "lab" {
		expected := filepath.Join(config, "Harbor")
		if dir != "" && dir != expected {
			return "", errors.New("live Harbor requires the existing production profile")
		}
		dir = expected
		if os.Getenv("HARBOR_DESKTOP") == "1" && os.Getenv("HARBOR_CREATE_PROFILE") == "1" {
			if err := os.Mkdir(dir, 0700); err != nil {
				return "", errors.New("cannot create a new live profile here")
			}
			return dir, os.Setenv("HARBOR_DATA_DIR", dir)
		}
		if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
			return "", errors.New("existing Harbor directory required")
		}
		if _, err := os.Lstat(filepath.Join(dir, ".harbor-lab")); !os.IsNotExist(err) {
			return "", errors.New("refusing lab profile in live mode")
		}
		for _, name := range []string{"harbor.sqlite", "app.key"} {
			info, err := os.Lstat(filepath.Join(dir, name))
			if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Size() == 0 {
				return "", errors.New("existing Harbor profile required")
			}
		}
		return dir, os.Setenv("HARBOR_DATA_DIR", dir)
	}
	if err := os.Setenv("HARBOR_MODE", "lab"); err != nil {
		return "", err
	}
	if dir == "" {
		dir = filepath.Join(config, "Harbor Dev")
	}
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "\n\r\"%$") {
		return "", errors.New("invalid lab path")
	}
	dir = filepath.Clean(dir)
	base := dir
	for {
		if _, err := os.Lstat(base); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return "", err
		}
		base = filepath.Dir(base)
	}
	resolved, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", err
	}
	rel, _ := filepath.Rel(base, dir)
	dir = filepath.Join(resolved, rel)
	if real, e := filepath.EvalSymlinks(config); e == nil {
		config = real
	}
	prod := strings.ToLower(filepath.Join(config, "Harbor"))
	if strings.HasPrefix(strings.ToLower(dir)+"/", prod+"/") {
		return "", errors.New("refusing production data in a lab build")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("lab directory must be private")
	}
	marker := filepath.Join(dir, ".harbor-lab")
	if _, err = os.Lstat(marker); os.IsNotExist(err) {
		for _, name := range []string{"app.key", "harbor.sqlite"} {
			if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
				return "", errors.New("refusing a non-lab profile")
			}
		}
		if err = os.WriteFile(marker, []byte("lab-v1"), 0600); err != nil {
			return "", err
		}
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "lab-v1" {
		return "", errors.New("invalid lab profile")
	}
	for _, name := range []string{"app.key", "harbor.sqlite", "harbor.sqlite-wal", "harbor.sqlite-shm"} {
		if i, e := os.Lstat(filepath.Join(dir, name)); e == nil && (!i.Mode().IsRegular() || i.Sys().(*syscall.Stat_t).Nlink != 1) {
			return "", errors.New("unsafe lab file")
		}
	}
	os.Setenv("HARBOR_DATA_DIR", dir)
	os.Setenv("HARBOR_SSH_CONFIG", "/dev/null")
	if os.Getenv("HARBOR_PORT") == "" {
		os.Setenv("HARBOR_PORT", "8010")
	}
	return dir, nil
}
