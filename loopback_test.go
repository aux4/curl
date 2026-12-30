package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLoopbackRedirectBoundary(t *testing.T) {
	for _, v := range []string{"http://localhost:9876/callback", "http://127.0.0.1:9876/callback"} {
		if !localRedirect(v) {
			t.Errorf("rejected %s", v)
		}
	}
	for _, v := range []string{"http://localhost:9876/other", "http://localhost:0/callback", "http://localhost:9876/callback?query", "http://localhost:9876/callback#hash", "http://localhost.test:9876/callback", "http://foo@localhost:9876/callback", "http://0.0.0.0:9876/callback", "http://localhost:9876/callback/..", "http://localhost:65536/callback"} {
		if localRedirect(v) {
			t.Errorf("unsafe redirect accepted %s", v)
		}
	}
}

func TestLocalDynamicGrant(t *testing.T) {
	for _, outcome := range []string{"succeeded", "failed", "declined"} {
		t.Run(outcome, func(t *testing.T) { testLocalGrant(t, outcome) })
	}
}

func testLocalGrant(t *testing.T, outcome string) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	redirect := "http://localhost:" + strconv.Itoa(port) + "/callback"
	token := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.FormValue("redirect_uri") != redirect || r.FormValue("code") != "local-code" || r.FormValue("client_secret") != "private" || r.FormValue("client_id") != "dynamic" || r.FormValue("code_verifier") != "" {
			t.Error("unexpected exchange")
		}
		if outcome == "failed" {
			fmt.Fprint(w, `{"ok":false,"error":"private"}`)
			return
		}
		if outcome == "declined" {
			t.Error("unexpected token request")
		}
		fmt.Fprint(w, `{"ok":true,"access_token":"installed","app_id":"A123","team":{"id":"T123"}}`)
	}))
	defer token.Close()
	c := dynamicClient{"dynamic", "private"}
	session := filepath.Join(t.TempDir(), "pending")
	_, err = beginGrant(c, session, "https://example.org/authorize", token.URL, redirect, `{"team":"T123","scope":"chat:write"}`, "false")
	if err != nil {
		t.Fatal(err)
	}
	var p pendingGrant
	if err = privateJSON(session, &p); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.URL, "private") {
		t.Fatal("secret in authorization URL")
	}
	done := make(chan error, 1)
	go func() {
		grant, err := completeGrant(c, session, "", token.URL, token.Client().Transport)
		if err == nil {
			raw, _ := json.Marshal(grant)
			if !strings.Contains(string(raw), `"access_token":"installed"`) {
				err = fmt.Errorf("missing provider grant")
			}
		}
		done <- err
	}()
	client := &http.Client{Timeout: 2 * time.Second}
	endpoint := redirect + "?state="
	var r *http.Response
	for i := 0; i < 100; i++ {
		r, err = client.Get(endpoint + "wrong&code=unexpected")
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 400 {
		t.Fatal("wrong state accepted")
	}
	query, title := "&code=local-code", "Authentication "+outcome
	if outcome == "declined" {
		query, title = "&error=access_denied", "Authorization declined"
	}
	r, err = client.Get(endpoint + url.QueryEscape(p.State) + query)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK || !strings.Contains(string(b), "<h1>"+title+"</h1>") || strings.Contains(string(b), "private") || strings.Contains(string(b), "local-code") || strings.Contains(string(b), "installed") || r.Header.Get("Content-Type") != "text/html; charset=utf-8" || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("expected a callback result page without credentials")
	}
	select {
	case err = <-done:
		if (err == nil) != (outcome == "succeeded") {
			t.Fatalf("unexpected exchange outcome: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("exchange timed out")
	}
	if _, err = completeGrant(c, session, "", token.URL, token.Client().Transport); err == nil {
		t.Fatal("replayed grant")
	}
}
