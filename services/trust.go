package services

import (
	"app/models"
	"context"
	"errors"
	"sync"

	"go.laravel.com/model"
)

// Each native grant owns a separate SSH connection and cancellation boundary.
type grant struct {
	session AdminSession
	ctx     context.Context
	cancel  context.CancelFunc
	scope   string
	running sync.Mutex
}

func (a *AdminSession) SetTrust(parent context.Context, scope, state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.grants == nil {
		a.grants = make(map[string]*grant)
	}
	if old := a.grants[scope]; old != nil {
		old.cancel()
		old.session.Lock()
	}
	delete(a.grants, scope)
	if a.current != nil && a.current.scope == scope {
		a.closeLocked()
	}
	switch state {
	case "trusted":
		ctx, cancel := context.WithCancel(parent)
		a.grants[scope] = &grant{ctx: ctx, cancel: cancel, scope: scope}
	case "paused":
		a.grants[scope] = nil
	}
}

// Disconnect drops a stale SSH link after reboot without changing the native grant.
func (a *AdminSession) Disconnect(s models.Server) {
	scope := SessionScope(s)
	a.mu.Lock()
	defer a.mu.Unlock()
	if g := a.grants[scope]; g != nil {
		g.session.Lock()
	}
	if a.current != nil && a.current.scope == scope {
		a.closeLocked()
	}
}

func (a *AdminSession) access(s models.Server) (*grant, bool) {
	scope := SessionScope(s)
	a.mu.Lock()
	defer a.mu.Unlock()
	g, ok := a.grants[scope]
	return g, ok
}

func (a *AdminSession) Trust(s models.Server) string {
	g, ok := a.access(s)
	if !ok {
		return ""
	}
	if g == nil || g.ctx.Err() != nil {
		return "paused"
	}
	if g.session.Status(s) == "denied" {
		return "attention"
	}
	return "trusted"
}

func (g *grant) run(ctx context.Context, s models.Server, program []byte, prompt Prompt) ([]byte, error) {
	if !g.running.TryLock() {
		return nil, errors.New("administrator session in use")
	}
	defer g.running.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if err := g.ensure(ctx, s); err != nil {
			return nil, err
		}
		out, err := g.session.run(ctx, s, program, prompt)
		// Only the helper's pre-execution timestamp check can signal expiry.
		if !errors.Is(err, errBeforeStart) {
			return out, err
		}
		g.session.Lock()
	}
	return nil, ErrLocked
}
func (g *grant) ensure(ctx context.Context, s models.Server) error {
	if g.ctx.Err() != nil || ctx.Err() != nil || SessionScope(s) != g.scope {
		return ErrLocked
	}
	switch g.session.Status(s) {
	case "unlocked":
		return nil
	case "busy":
		return errors.New("administrator session in use")
	case "denied":
		return ErrLocked
	}
	scope := g.scope
	secret, err := Dialog(ctx, scope, "", "credential")
	defer clear(secret)
	if g.ctx.Err() != nil || ctx.Err() != nil || scope != SessionScope(s) {
		return ErrLocked
	}
	if err != nil {
		g.session.mu.Lock()
		g.session.failed = scope
		g.session.mu.Unlock()
		return ErrLocked
	}
	return g.session.unlock(g.ctx, s, secret, g.scope)
}

func ServerDialog(ctx context.Context, s models.Server, title, body, kind string) ([]byte, error) {
	if kind == "approve" && s.ID > 0 {
		switch From(ctx).Administrator.Trust(s) {
		case "trusted":
			Stage(ctx, "Authorized by server trust")
			return []byte("APPLY"), nil
		case "paused", "attention":
			return nil, ErrLocked
		}
	}
	return Dialog(ctx, title, body, kind)
}
func ReviewServer(ctx context.Context, id int64, title, body, kind string) ([]byte, error) {
	if id == 0 {
		return Dialog(ctx, title, body, kind)
	}
	s, err := model.Find[models.Server](ctx, id)
	if err != nil {
		return nil, err
	}
	return ServerDialog(ctx, s, title, body, kind)
}
