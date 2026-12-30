package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"
)

var errDeclined = errors.New("OAuth authorization declined")

// HTTP is allowed only on these exact loopback destinations. Keep the
// authorization server and token endpoint HTTPS-only for dynamic clients.
func localRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
		return false
	}
	port, err := strconv.Atoi(u.Port())
	return err == nil && port > 0 && port <= 65535 && raw == "http://"+u.Hostname()+":"+strconv.Itoa(port)+"/callback"
}

// The URL is announced only after binding. An unrelated request, wrong
// state or prefetched URL must not consume the outstanding grant.
func waitForCallbackCode(redirect, state, authorize string, deadline time.Time) (string, func(bool), error) {
	if !localRedirect(redirect) || state == "" {
		return "", nil, errors.New("invalid loopback OAuth callback")
	}
	u, _ := url.Parse(redirect)
	listener, err := net.Listen("tcp4", "127.0.0.1:"+u.Port())
	if err != nil {
		return "", nil, fmt.Errorf("cannot listen on loopback port %s: %w", u.Port(), err)
	}
	type result struct {
		code string
		err  error
	}
	stopped := make(chan struct{})

	results := make(chan result)
	completed := make(chan bool, 1)
	claimed := make(chan struct{}, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		q := r.URL.Query()
		if r.Method != "GET" || r.Host != u.Host || r.URL.Path != "/callback" || len(q["state"]) != 1 || q.Get("state") != state {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		res := result{code: q.Get("code")}
		if q.Get("error") != "" {
			res = result{err: errDeclined}
		} else if len(q["code"]) != 1 || res.code == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case claimed <- struct{}{}:
		default:
			w.WriteHeader(http.StatusConflict)
			return
		}
		select {
		case results <- res:
		case <-stopped:
			<-claimed
			return
		}
		// The browser must wait for the token endpoint, even after a valid redirect.
		if res.err != nil {
			showResult(w, "Authorization declined", "Return to aux4 if you want to try again.", false)
		} else if <-completed {
			showResult(w, "Authentication succeeded", "You can close this tab and return to aux4.", true)
		} else {
			showResult(w, "Authentication failed", "Return to aux4 for details and try again.", false)
		}
	})
	srv := http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(listener) }()
	shutdown := func() {
		close(stopped)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			srv.Close()
		}
	}
	fmt.Fprintf(os.Stderr, "Open this URL in your browser to authorize:\n\n%s\n\nWaiting for callback on port %s...\n", authorize, u.Port())
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case v := <-results:
		if v.err != nil {
			shutdown()
			return "", nil, v.err
		}
		return v.code, func(ok bool) {
			completed <- ok
			shutdown()
		}, nil
	case e := <-failed:
		shutdown()
		return "", nil, e
	case <-timer.C:
		shutdown()
		return "", nil, errors.New("timed out waiting for callback")
	}
}

var resultPage = template.Must(template.New("oauth").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} · aux4</title>
<style>
body{margin:0;display:grid;place-items:center;min-height:100vh;background:#f4f6fa;color:#182237;font:16px/1.5 system-ui,sans-serif}
main{margin:1rem;padding:2.5rem;text-align:center;background:white;border:1px solid #dee4ed;border-radius:20px;box-shadow:0 10px 30px #16223a09}
b{display:block;font-size:21px;letter-spacing:-1px}
span{display:block;width:56px;margin:1.75rem auto 1rem;border-radius:50%;font:32px/56px system-ui;background:#fee9e5;color:#a62b1b}
.success{background:#dcf8ea;color:#08754c}
h1{font-size:clamp(1.25rem,5vw,1.6rem);margin:0}p{color:#53627a;margin:.5rem 0 0}
</style></head><body><main><b>aux4</b>
{{if .Success}}<span aria-hidden="true" class="success">✓</span>{{else}}<span aria-hidden="true">!</span>{{end}}
<h1>{{.Title}}</h1><p>{{.Message}}</p></main></body></html>`))

func showResult(w http.ResponseWriter, title, message string, success bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	renderResult(w, title, message, success)
}
func renderResult(w io.Writer, title, message string, success bool) {
	_ = resultPage.Execute(w, struct {
		Title, Message string
		Success        bool
	}{title, message, success})
}
