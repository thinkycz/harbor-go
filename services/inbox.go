package services

import (
	"app/models"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Keep remote credentials inside Harbor. Only a short-lived local session reaches the tunnel.
func OpenInbox(ctx context.Context, s models.Server, port int, secret string) error {
	if port < 1024 || port > 65535 || len(secret) != 64 || os.Getenv("HARBOR_DESKTOP") != "1" {
		return ErrLocked
	}
	args, e := sshOptions(ctx, serverConn(s), os.Getenv("HARBOR_SSH_CONFIG"))
	if e != nil {
		return e
	}
	target, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	addr := target.Addr().String()
	target.Close()
	for i, v := range args {
		if v == "-oClearAllForwardings=yes" {
			args[i] = "-oExitOnForwardFailure=yes"
		}
	}
	tunnel, stop := context.WithTimeout(context.Background(), 10*time.Minute)
	proc := exec.CommandContext(tunnel, "ssh", append(args, "-N", "-L", addr+":127.0.0.1:"+strconv.Itoa(port), "--", s.Host)...)
	if e = proc.Start(); e != nil {
		stop()
		return e
	}
	go func() { _ = proc.Wait(); stop() }()
	admin := From(ctx).Administrator
	for i := 0; i < 60; i++ {
		select {
		case <-tunnel.Done():
			return ErrSessionLost
		case <-time.After(100 * time.Millisecond):
		}
		if c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond); err == nil {
			c.Close()
			break
		}
		if i == 59 {
			stop()
			return errors.New("Inbox tunnel unavailable")
		}
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		stop()
		return e
	}
	host := listener.Addr().String()
	token := rand.Text()
	dest, _ := url.Parse("http://" + addr)
	proxy := httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(dest)
		r.Out.Header.Del("Cookie")
		r.Out.SetBasicAuth("harbor", secret)
	}, ModifyResponse: func(r *http.Response) error { r.Header.Del("Set-Cookie"); return nil }}
	server := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		if state := admin.Status(s); r.Host != host || tunnel.Err() != nil || (state != "unlocked" && state != "busy") {
			http.Error(w, "Locked", 403)
			return
		}
		if r.URL.Path == "/"+token {
			http.SetCookie(w, &http.Cookie{Name: "inbox_" + strings.Split(host, ":")[1], Value: token, HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/", MaxAge: 600})
			http.Redirect(w, r, "/", 303)
			return
		}
		cookie, err := r.Cookie("inbox_" + strings.Split(host, ":")[1])
		if err != nil || cookie.Value != token || r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "Read-only inbox", 403)
			return
		}
		proxy.ServeHTTP(w, r)
	})}
	go func() { _ = server.Serve(listener); stop() }()
	go func() {
		defer server.Close()
		defer stop()
		for {
			select {
			case <-tunnel.Done():
				return
			case <-time.After(time.Second):
				if status := admin.Status(s); status != "unlocked" && status != "busy" {
					return
				}
			}
		}
	}()
	if e = exec.Command("open", "http://"+host+"/"+token).Run(); e != nil {
		stop()
	}
	return e
}
