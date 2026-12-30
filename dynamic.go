package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"
)

// Dynamic clients are scoped to one authorization. Never put the secret in
// the authorization URL, the session, a process argument or a provider store.
type dynamicClient struct {
	ClientID     string
	ClientSecret string
}

type pendingGrant struct {
	URL      string            `json:"url"`
	Params   map[string]string `json:"params"`
	ClientID string            `json:"clientId"`
	State    string            `json:"state"`
	Redirect string            `json:"redirectUri"`
	TokenURL string            `json:"tokenUrl"`
	Verifier string            `json:"codeVerifier,omitempty"`
	Expires  int64             `json:"expires"`
}

func privateJSON(path string, dest any) error {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || (runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0) {
		return fmt.Errorf("expected a private regular file (0600): %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, dest) != nil {
		return errors.New("cannot read private JSON file")
	}
	return nil
}

func httpsEndpoint(raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("OAuth endpoints must be HTTPS URLs without credentials or fragments")
	}
	return u, nil
}

func beginGrant(c dynamicClient, path, authURL, tokenURL, redirect, params, pkce string) (any, error) {
	u, e := httpsEndpoint(authURL)
	if e != nil {
		return nil, e
	}
	if _, e = httpsEndpoint(tokenURL); e != nil {
		return nil, e
	}
	if _, e = httpsEndpoint(redirect); e != nil && !localRedirect(redirect) {
		return nil, e
	}
	extra := map[string]string{}
	if params != "" && (json.Unmarshal([]byte(params), &extra) != nil || extra == nil) {
		return nil, errors.New("params must be a JSON object of strings")
	}
	q := u.Query()
	for k, v := range extra {
		q.Set(k, v)
	}
	for _, key := range []string{"client_secret", "code_verifier", "code_challenge", "code_challenge_method", "access_token", "refresh_token", "code"} {
		if q.Has(key) {
			return nil, errors.New("reserved OAuth parameter: " + key)
		}
	}
	nonce := make([]byte, 32)
	if _, e = rand.Read(nonce); e != nil {
		return nil, e
	}
	p := pendingGrant{ClientID: c.ClientID, State: hex.EncodeToString(nonce), Redirect: redirect, TokenURL: tokenURL, Expires: time.Now().Add(5 * time.Minute).Unix()}
	q.Set("state", p.State)
	q.Set("client_id", c.ClientID)
	q.Set("response_type", "code")
	q.Set("redirect_uri", redirect)
	if pkce != "false" {
		p.Verifier, e = generateCodeVerifier()
		if e != nil {
			return nil, e
		}
		q.Set("code_challenge", generateCodeChallenge(p.Verifier))
		q.Set("code_challenge_method", "S256")
	}
	u.RawQuery = q.Encode()
	p.URL, p.Params = u.String(), extra
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	e = json.NewEncoder(f).Encode(p)
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		os.Remove(path)
		return nil, errors.New("could not persist OAuth session")
	}
	return map[string]any{"url": u.String(), "state": p.State, "expires": p.Expires}, nil
}

func completeGrant(c dynamicClient, path, responseFile, expectedTokenURL string, transport http.RoundTripper) (result any, errResult error) {
	var p pendingGrant
	if e := privateJSON(path, &p); e != nil {
		return nil, e
	}
	if p.ClientID != c.ClientID || p.TokenURL != expectedTokenURL || p.State == "" {
		return nil, errors.New("OAuth client, endpoint or state mismatch")
	}
	if _, e := httpsEndpoint(p.TokenURL); e != nil {
		return nil, e
	}
	if time.Now().Unix() >= p.Expires {
		return nil, errors.New("OAuth session expired")
	}
	var r struct{ State, Code, Error string }
	if responseFile == "" {
		if !localRedirect(p.Redirect) {
			return nil, errors.New("hosted OAuth requires --responseFile")
		}
		u, err := httpsEndpoint(p.URL)
		if err != nil || u.Query().Get("state") != p.State || u.Query().Get("client_id") != c.ClientID || u.Query().Get("redirect_uri") != p.Redirect {
			return nil, errors.New("invalid pending authorization URL")
		}
		var finish func(bool)
		r.Code, finish, err = waitForCallbackCode(p.Redirect, p.State, p.URL, time.Unix(p.Expires, 0))
		if err != nil {
			if errors.Is(err, errDeclined) {
				_ = os.Remove(path)
			}
			return nil, err
		}
		defer func() { finish(errResult == nil) }()
	} else {
		if e := privateJSON(responseFile, &r); e != nil {
			return nil, e
		}
		if p.State != r.State {
			return nil, errors.New("OAuth client, endpoint or state mismatch")
		}
	}
	// Only one completion may redeem this session.
	if e := os.Remove(path); e != nil {
		return nil, errors.New("OAuth session unavailable")
	}
	if r.Error != "" || r.Code == "" {
		return nil, errors.New("OAuth authorization declined or missing code")
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {c.ClientID},
		"client_secret": {c.ClientSecret},
		"code":          {r.Code},
		"redirect_uri":  {p.Redirect},
	}
	if p.Verifier != "" {
		form.Set("code_verifier", p.Verifier)
	}
	client := http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.PostForm(p.TokenURL, form)
	if e != nil {
		return nil, errors.New("OAuth exchange request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("OAuth exchange failed (HTTP %d)", resp.StatusCode)
	}
	var grant map[string]json.RawMessage
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&grant) != nil || grant == nil {
		return nil, errors.New("invalid OAuth token response")
	}
	if _, bad := grant["error"]; bad || string(grant["ok"]) == "false" {
		return nil, errors.New("provider rejected OAuth exchange")
	}
	if len(grant) == 0 {
		return nil, errors.New("provider did not return an OAuth grant")
	}
	return grant, nil
}

func dynamicGrant(action string, args []string) (any, error) {
	if len(args) < 2 {
		return nil, errors.New("credentialsFile and sessionFile are required")
	}
	var c dynamicClient
	if err := privateJSON(args[0], &c); err != nil {
		return nil, err
	}
	if strings.TrimSpace(c.ClientID) == "" || c.ClientSecret == "" {
		return nil, errors.New("clientId and clientSecret required")
	}
	if action == "oauth-begin" && len(args) == 7 {
		return beginGrant(c, args[1], args[2], args[3], args[4], args[5], args[6])
	}
	if action == "oauth-complete" && len(args) == 4 {
		return completeGrant(c, args[1], args[2], args[3], nil)
	}
	return nil, errors.New("missing dynamic authorization parameters")
}
