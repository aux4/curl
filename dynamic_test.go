package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDynamicClients(t *testing.T) {
	for _, pkce := range []string{"true", "false"} {
		t.Run(pkce, func(t *testing.T) {
			dir := t.TempDir()
			p, r := filepath.Join(dir, "pending"), filepath.Join(dir, "response")
			client := dynamicClient{"client-A", "a&secret"}
			const redirect = "https://callback.example/api/provider/callback"
			var session pendingGrant
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != "POST" || req.URL.RawQuery != "" || req.FormValue("client_secret") != client.ClientSecret || req.FormValue("client_id") != client.ClientID || req.FormValue("code") != "once" || req.FormValue("redirect_uri") != redirect || req.FormValue("code_verifier") != session.Verifier {
					t.Error("unexpected token request")
				}
				w.Write([]byte(`{"access_token":"test","app_id":"A","authed_user":{"id":"U"}}`))
			}))
			defer server.Close()
			if _, err := beginGrant(client, p, "https://auth.example/oauth", server.URL, redirect, `{"scope":"read,write","team":"T123"}`, pkce); err != nil {
				t.Fatal(err)
			}
			if err := privateJSON(p, &session); err != nil {
				t.Fatal(err)
			}
			u, _ := url.Parse(session.URL)
			if u.Query().Get("team") != "T123" || u.Query().Get("client_id") != "client-A" || u.Query().Get("state") != session.State || strings.Contains(session.URL, "secret") || (pkce == "true") != (session.Verifier != "") {
				t.Fatal("bad authorization URL")
			}
			if pkce == "true" && u.Query().Get("code_challenge") != generateCodeChallenge(session.Verifier) {
				t.Fatal("bad challenge")
			}
			if _, err := beginGrant(client, p, "https://auth.example/oauth", server.URL, redirect, "", pkce); err == nil {
				t.Fatal("overwrote pending grant")
			}
			write := func(state string) {
				b, _ := json.Marshal(map[string]string{"state": state, "code": "once"})
				if err := os.WriteFile(r, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			finish := func(c dynamicClient, endpoint string) (any, error) {
				return completeGrant(c, p, r, endpoint, server.Client().Transport)
			}
			write("wrong")
			if _, err := finish(client, server.URL); err == nil {
				t.Fatal("state mismatch accepted")
			}
			write(session.State)
			if _, err := finish(dynamicClient{"client-B", "other"}, server.URL); err == nil {
				t.Fatal("wrong client accepted")
			}
			if _, err := finish(client, "https://wrong.example"); err == nil {
				t.Fatal("endpoint mismatch accepted")
			}
			result, err := finish(client, server.URL)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(result)
			if !strings.Contains(string(raw), "authed_user") {
				t.Fatal("lost provider fields")
			}
			if _, err := finish(client, server.URL); err == nil {
				t.Fatal("replayed grant")
			}
		})
	}
}

func TestDynamicValidation(t *testing.T) {
	c := dynamicClient{"id", "secret"}
	for _, key := range []string{"client_secret", "code_verifier", "access_token"} {
		if _, err := beginGrant(c, filepath.Join(t.TempDir(), "pending"), "https://example.org", "https://example.org", "https://callback.example", `{"`+key+`":"unsafe"}`, "true"); err == nil {
			t.Fatal("allowed sensitive parameter")
		}
	}
	for _, endpoint := range []string{"http://example.org", "https://user:pwd@example.org", "https://example.org/#fragment"} {
		if _, err := httpsEndpoint(endpoint); err == nil {
			t.Fatal("invalid endpoint accepted")
		}
	}
}

func TestDynamicRefusesRedirectAndReplay(t *testing.T) {
	dir := t.TempDir()
	client := dynamicClient{"test-id", "test-secret"}
	session := filepath.Join(dir, "pending")
	response := filepath.Join(dir, "response")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" {
			t.Error("token redirect followed")
		}
		http.Redirect(w, r, "/other", 307)
	}))
	defer server.Close()
	tokenURL := server.URL + "/token"
	_, err := beginGrant(client, session, "https://auth.example", tokenURL, "https://callback.example", "", "true")
	if err != nil {
		t.Fatal(err)
	}
	var p pendingGrant
	if err = privateJSON(session, &p); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"state": p.State, "code": "test-code"})
	if err = os.WriteFile(response, body, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = completeGrant(client, session, response, tokenURL, server.Client().Transport)
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatal("expected redirect refusal", err)
	}
	if _, err = os.Stat(session); !os.IsNotExist(err) {
		t.Fatal("session was not consumed")
	}
}
