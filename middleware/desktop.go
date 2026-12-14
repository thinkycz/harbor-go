package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"go.laravel.com/web"
	"io"
)

// Initialized once from the native parent's private pipe, before serving.
var desktopSecret string

func ConfigureDesktop(r io.Reader) error {
	var raw [32]byte
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return errors.New("missing launch credential")
	}
	desktopSecret = hex.EncodeToString(raw[:])
	return nil
}

func desktopCheck(r *web.Request) *web.Response {
	if desktopSecret == "" {
		return nil
	}
	if r.URL.Path == "/desktop-ready" {
		sum := sha256.Sum256([]byte(desktopSecret))
		return web.Text(hex.EncodeToString(sum[:])).WithHeader("Cache-Control", "no-store")
	}
	cookie, err := r.Cookie("harbor_desktop")
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(desktopSecret)) != 1 {
		return web.Abort(403)
	}
	return nil
}
