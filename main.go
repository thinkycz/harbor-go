package main

import (
	"app/commands"
	"app/services"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"

	"app/actions"
	"app/bootstrap"
	"app/middleware"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if len(os.Args) == 4 && os.Args[1] == "desktop:review" {
		return commands.OpenTerminal(os.Args[2], os.Args[3])
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if distribution == "production" && os.Getenv("HARBOR_MODE") != "lab" && os.Getenv("HARBOR_DESKTOP") != "1" && (len(os.Args) == 1 || os.Args[1] == "serve") {
		return errors.New("open Harbor.app to start the live service")
	}
	if os.Getenv("HARBOR_DESKTOP") == "1" {
		if err := middleware.ConfigureDesktop(os.Stdin); err != nil {
			return err
		}

	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir, err = runtimeDirectory(dir)
	if err != nil {
		return err
	}
	syscall.Umask(0077)
	if len(os.Args) == 2 && os.Args[1] == "mcp" {
		return agentBridge(dir)
	}
	port := 8000
	if value := os.Getenv("HARBOR_PORT"); value != "" {
		port, err = strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return errors.New("invalid HARBOR_PORT")
		}
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	base, cleanup, err := assetDirectory()
	if err != nil {
		return err
	}
	defer cleanup()
	app, err := openHarbor(dir, base, addr)
	if err != nil {
		return err
	}
	defer app.Close()
	if len(os.Args) == 3 && os.Args[1] == "audit:inventory" {
		id, err := strconv.ParseInt(os.Args[2], 10, 64)
		if err != nil {
			return err
		}
		return actions.Audit(app.Context(ctx), id)
	}

	c := console.New(os.Stdin, os.Stdout, os.Stderr)
	if len(os.Args) > 1 && os.Args[1] != "serve" {
		return app.Call(ctx, c, os.Args[1:]...)
	}
	lock, err := os.OpenFile(filepath.Join(dir, "serve.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("Harbor already running for this profile")
	}
	if len(os.Args) > 2 {
		return errors.New("usage: harbor serve (set HARBOR_PORT to change port)")
	}
	if err := app.Call(ctx, c, "migrate", "--force"); err != nil {
		return fmt.Errorf("initialize Harbor: %w", err)
	}
	if err := services.RestoreActivity(app.Context(ctx)); err != nil {
		return err
	}
	if raw := os.Getenv("HARBOR_INITIAL_SCOPES"); os.Getenv("HARBOR_DESKTOP") == "1" && raw != "" {
		count, err := strconv.Atoi(raw)
		if err != nil || count < 0 {
			return errors.New("invalid initial trust count")
		}
		if err := initialTrust(app.Context(ctx), os.Stdin, count); err != nil {
			return err
		}
	}
	if err := actions.Startup(app.Context(ctx)); err != nil {
		return err
	}
	if os.Getenv("HARBOR_DESKTOP") == "1" {
		host := app.Context(ctx)
		stop, err := desktopListener(host)
		if err != nil {
			return err
		}
		defer stop()
		stopAgent, err := agentListener(host, dir)
		if err != nil {
			return err
		}
		defer stopAgent()
		if distribution == "production" && !services.Laboratory() {
			go registerCodex(host)
		}
		go nativeInput(host, os.Stdin, cancel)
	}
	return app.Serve(ctx, addr)
}

func openHarbor(dir, base, addr string) (*laravel.App, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("Harbor needs a private data directory (mode 0700)")
	}
	path := filepath.Join(dir, "app.key")
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		raw := make([]byte, 32)
		if _, err = rand.Read(raw); err != nil {
			return nil, err
		}
		key = []byte("base64:" + base64.StdEncoding.EncodeToString(raw))
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		_, writeErr := file.Write(key)
		if err = errors.Join(writeErr, file.Close()); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) == 0 {
		return nil, errors.New("empty Harbor app key")
	}
	if strings.Contains(dir, "?") {
		return nil, errors.New("unsupported ? in data directory")
	}
	database := "sqlite://" + filepath.Join(dir, "harbor.sqlite")
	options := bootstrap.Options()
	options.Env = config.NewEnv(map[string]string{
		"APP_NAME":          "Harbor",
		"APP_KEY":           string(key),
		"APP_URL":           "http://" + addr,
		"APP_BASE_PATH":     base,
		"DATABASE_URL":      database,
		"SESSION_DRIVER":    "database",
		"CACHE_STORE":       "database",
		"QUEUE_CONNECTION":  "sync",
		"OTEL_SDK_DISABLED": "true",
	})
	return laravel.New(options)
}
