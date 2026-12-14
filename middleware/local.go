package middleware

import (
	"net/http"

	"go.laravel.com/web"
)

type Local struct{ Origin string }

func (m Local) Handle(r *web.Request, next web.Next) *web.Response {
	if "http://"+r.Host != m.Origin {
		return web.Abort(http.StatusForbidden)
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != m.Origin {
		return web.Abort(http.StatusForbidden)
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "none" && site != "same-origin" {
		return web.Abort(http.StatusForbidden)
	}
	if response := desktopCheck(r); response != nil {
		return response
	}
	return next(r)
}
