package services

import (
	"app/models"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed session.py
var sessionProgram string

var ErrLocked = errors.New("administrator session locked or expired")
var ErrSessionLost = errors.New("administrator session interrupted. Verify the remote state before retrying")

type Prompt func(text string, ask, hidden bool) ([]byte, error)
type frame struct {
	State, User, Prompt string
	Hidden              bool
	Output              []byte
}
type link struct {
	scope  string
	input  io.WriteCloser
	reader *bufio.Scanner
	cancel context.CancelFunc
	timer  *time.Timer
	busy   bool
}
type AdminSession struct {
	mu      sync.Mutex
	grants  map[string]*grant
	current *link
	failed  string
}

func SessionScope(s models.Server) string {
	identity := "sudo"
	if Laboratory() {
		data, _ := os.ReadFile(filepath.Join(os.Getenv("HARBOR_DATA_DIR"), "known_hosts"))
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, s.Host+" ") {
				identity += fmt.Sprintf("%x", sha256.Sum256([]byte(line)))
			}
		}
	}
	return models.PlanDigest(s, models.Project{}, identity)
}
func (a *AdminSession) closeLocked() {
	if l := a.current; l != nil {
		l.timer.Stop()
		l.cancel()
		a.current = nil
	}
	a.failed = ""
}
func (a *AdminSession) Lock() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeLocked()
	for scope, g := range a.grants {
		if g != nil {
			g.cancel()
			g.session.Lock()
			a.grants[scope] = nil
		}
	}
}
func (a *AdminSession) LockServer(s models.Server) {
	a.SetTrust(context.Background(), SessionScope(s), "")
}
func (a *AdminSession) Status(s models.Server) string {
	if g, ok := a.access(s); ok {
		if g == nil || g.ctx.Err() != nil {
			return "locked"
		}
		state := g.session.Status(s)
		if state == "locked" {
			return "unlocked"
		}
		return state
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	scope := SessionScope(s)
	if a.failed == scope {
		return "denied"
	}
	if a.current == nil || a.current.scope != scope {
		return "locked"
	}
	if a.current.busy {
		return "busy"
	}
	return "unlocked"
}

func (l *link) next() (frame, error) {
	var f frame
	if !l.reader.Scan() || json.Unmarshal(l.reader.Bytes(), &f) != nil {
		return f, ErrSessionLost
	}
	return f, nil
}

func (a *AdminSession) Unlock(parent context.Context, s models.Server, password []byte) error {
	return a.unlock(parent, s, password, SessionScope(s))
}
func (a *AdminSession) unlock(parent context.Context, s models.Server, password []byte, scope string) error {
	defer clear(password)
	if !ManagementOS(s.OS) && !Laboratory() {
		return errors.New("Administrator tasks require Ubuntu or Debian")
	}
	if s.ID <= 0 || s.RemoteUser == "" || s.RemoteUser == "root" || len(password) == 0 || len(password) > 1024 || bytes.ContainsAny(password, "\r\n\x00") {
		return ErrLocked
	}
	c := Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}
	args, err := sshOptions(parent, c, os.Getenv("HARBOR_SSH_CONFIG"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	command := `cd / && exec /usr/bin/python3 -IBu -c 'import base64;exec(base64.b64decode("` + base64.StdEncoding.EncodeToString([]byte(sessionProgram)) + `"))'`
	cmd := exec.CommandContext(ctx, "ssh", append(args, "--", c.Host, command)...)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return ErrLocked
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return ErrLocked
	}
	l := &link{scope: scope, input: in, reader: bufio.NewScanner(out), cancel: cancel, busy: true}
	l.reader.Buffer(nil, 4<<20)
	a.mu.Lock()
	if a.current != nil && a.current.busy {
		a.mu.Unlock()
		cancel()
		return ErrLocked
	}
	a.closeLocked()
	l.timer = time.AfterFunc(40*time.Second, cancel)
	a.current = l
	a.mu.Unlock()
	if cmd.Start() != nil {
		a.mu.Lock()
		if a.current == l {
			a.closeLocked()
		}
		a.mu.Unlock()
		return ErrLocked
	}
	go func() {
		_ = cmd.Wait()
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.current == l {
			a.closeLocked()
			if l.busy {
				a.failed = l.scope
			}
		}
	}()
	greeting, err := l.next()
	if err == nil && greeting.User == s.RemoteUser && ctx.Err() == nil && scope == SessionScope(s) {
		_, err = in.Write(password)
		if err == nil {
			_, err = in.Write([]byte{'\n'})
		}
	} else {
		err = ErrLocked
	}
	clear(password)
	var reply frame
	if err == nil {
		reply, err = l.next()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != l {
		return ErrLocked
	}
	if err != nil || reply.State != "ready" || ctx.Err() != nil {
		a.closeLocked()
		a.failed = l.scope
		return ErrLocked
	}
	l.busy = false
	l.timer.Reset(15 * time.Minute)
	return nil
}

var errAdminTaskFailed = errors.New("administrator task did not confirm success")

var errBeforeStart = errors.New("sudo timestamp expired before execution")

func (a *AdminSession) Run(ctx context.Context, s models.Server, program []byte, prompt Prompt) ([]byte, error) {
	if g, ok := a.access(s); ok {
		if g == nil {
			return nil, ErrLocked
		}
		return g.run(ctx, s, program, prompt)
	}
	out, err := a.run(ctx, s, program, prompt)
	if errors.Is(err, errBeforeStart) {
		return nil, ErrLocked
	}
	return out, err
}
func (a *AdminSession) run(ctx context.Context, s models.Server, program []byte, prompt Prompt) ([]byte, error) {
	a.mu.Lock()
	l := a.current
	if l == nil || l.scope != SessionScope(s) {
		a.mu.Unlock()
		return nil, ErrLocked
	}
	if l.busy {
		a.mu.Unlock()
		return nil, errors.New("administrator session in use")
	}
	l.busy = true
	l.timer.Reset(25 * time.Minute)
	a.mu.Unlock()
	Stage(ctx, "Running the approved administrator check or change")
	stop := context.AfterFunc(ctx, l.cancel)
	complete := false
	defer func() {
		stop()
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.current == l {
			if complete {
				l.busy = false
				l.timer.Reset(15 * time.Minute)
			} else {
				a.closeLocked()
			}
		}
	}()
	if _, err := io.WriteString(l.input, base64.StdEncoding.EncodeToString(program)+"\n"); err != nil {
		return nil, ErrSessionLost
	}
	var output bytes.Buffer
	started := false
	for {
		f, err := l.next()
		if err != nil {
			return nil, err
		}
		switch {
		case f.State == "ok" || f.State == "failed":
			complete = true
			if f.State == "failed" {
				return nil, errAdminTaskFailed
			}
			return output.Bytes(), nil
		case f.State == "expired":
			if started {
				return nil, ErrSessionLost
			}
			return nil, errBeforeStart
		case len(f.Output) > 0:
			started = true
			if output.Len()+len(f.Output) > 2<<20 {
				return nil, ErrSessionLost
			}
			if prompt != nil {
				if _, err := prompt(string(f.Output), false, false); err != nil {
					return nil, ErrSessionLost
				}
			} else {
				output.Write(f.Output)
			}
		case f.Prompt != "" && prompt != nil:
			started = true
			reply, err := prompt(f.Prompt, true, f.Hidden)
			if err != nil || len(reply) > 4096 {
				clear(reply)
				return nil, ErrSessionLost
			}
			encoded := base64.StdEncoding.AppendEncode(nil, reply)
			clear(reply)
			encoded = append(encoded, '\n')
			_, err = l.input.Write(encoded)
			clear(encoded)
			if err != nil {
				return nil, ErrSessionLost
			}
		default:
			return nil, ErrSessionLost
		}
	}
}
