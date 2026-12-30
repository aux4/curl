package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebAuthorizeRandomState(t *testing.T) {
	var previous string
	for i := 0; i < 2; i++ {
		result, err := webAuthorize("https://example.org/login?existing=one", "id", "https://app.example/cb", "a,b a", "")
		if err != nil {
			t.Fatal(err)
		}
		a := result.(authorization)
		u, err := url.Parse(a.URL)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if len(a.State) < 22 || previous == a.State || q.Get("state") != a.State || q.Get("existing") != "one" || q.Get("scope") != "a b" || q.Get("code_challenge") != generateCodeChallenge(a.Verifier) {
			t.Fatal("invalid authorization URL")
		}
		previous = a.State
	}
}

func TestWebTokenRedirect(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("forwarded credentials to redirect target") }))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("client_secret") != "private-value" {
			t.Error("missing form secret")
		}
		w.Header().Set("Location", destination.URL)
		w.WriteHeader(307)
		fmt.Fprint(w, "private-value")
	}))
	defer server.Close()
	_, err := webTokens(server.URL, "id", "private-value", "body", url.Values{})
	if err == nil || strings.Contains(err.Error(), "private-value") {
		t.Fatal("unsafe redirect handling")
	}
}

func TestHostedCallback(t *testing.T) {
	t.Setenv("CLOUD_SYNC_URL", "")
	dir := t.TempDir()
	t.Setenv("CLOUD_STATE_DIR", dir)
	state := strings.Repeat("1", 64)
	for _, tc := range []struct {
		field      string
		httpStatus int
		result     sessionResult
	}{
		{`"code":"grant"`, 200, sessionResult{Status: "ready", Code: "grant"}},
		{`"error":"private-value"`, 200, sessionResult{Status: "error", Error: "access_denied"}},
		{`"code":"../invalid"`, 400, sessionResult{Status: "pending"}},
	} {
		response := sessionCallback("example", fmt.Sprintf(`{"state":"%s",%s}`, state, tc.field)).(map[string]any)
		data, _ := json.Marshal(response)
		if response["statusCode"] != tc.httpStatus || strings.Contains(string(data), "private-value") || strings.Contains(string(data), "grant") {
			t.Fatalf("unexpected callback response %s", data)
		}
		results := make(chan any, 2)
		for i := 0; i < 2; i++ {
			go func() { v, _ := pollSession("example_"+state, filepath.Join(dir, "example-sessions")); results <- v }()
		}
		first, second := <-results, <-results
		pending := sessionResult{Status: "pending"}
		if !(first == tc.result && second == pending || first == pending && second == tc.result) {
			t.Fatalf("unexpected poll results %v %v", first, second)
		}
	}
}
