package activity

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"

	"app/services"
	"go.laravel.com/web"
)

// Private results can contain a recovery path or management output. Never journal them.
var results sync.Map
var running sync.Map

type response struct {
	Pending bool `json:"pending"`
	Value   any  `json:"value,omitempty"`
	Failed  bool `json:"failed,omitempty"`
}

func Run(r *web.Request, server int64, title string, work func(context.Context) (any, error)) *web.Response {
	if r.Header.Get("X-Harbor-Background") != "1" {
		value, err := work(r)
		if err != nil && value == nil {
			return web.Abort(422)
		}
		return web.JSON(value).WithHeader("Cache-Control", "no-store")
	}
	if _, busy := running.LoadOrStore(server, true); busy {
		return web.Abort(409)
	}
	token := rand.Text()
	results.Store(token, response{Pending: true})
	r.Background(func(parent context.Context) error {
		defer running.Delete(server)
		ctx, cancel := context.WithTimeout(parent, 90*time.Minute)
		defer cancel()
		ctx = services.Begin(ctx, server, 0, "Harbor", title)
		result := response{Failed: true}
		defer func() {
			results.Store(token, result)
			time.AfterFunc(5*time.Minute, func() { results.Delete(token) })
			if result.Failed {
				services.Finish(ctx, errors.New("interrupted"))
			}
		}()
		if !services.AwaitStart(ctx, 3*time.Second) {
			result = response{Value: map[string]string{"message": "Cancelled before execution."}, Failed: true}
			return nil
		}
		value, err := work(ctx)
		services.Finish(ctx, err)
		result = response{Value: value, Failed: err != nil && value == nil}
		return nil
	})
	return web.JSON(map[string]string{"backgroundTicket": token}).WithHeader("Cache-Control", "no-store")
}
func Result(r *web.Request) *web.Response {
	form, err := r.Validate[struct {
		Ticket string `json:"ticket"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	value, ok := results.Load(form.Ticket)
	if !ok {
		return web.Abort(404)
	}
	return web.JSON(value).WithHeader("Cache-Control", "no-store")
}

func Cancel(r *web.Request) *web.Response {
	form, err := r.Validate[struct {
		Task string `json:"task"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]bool{"cancelled": services.CancelQueued(form.Task)})
}
