package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OAuth payloads may carry secrets even when the provider returns an error.
// Do not forward a grant to a redirect target or log response bodies.
var oauthWebClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func webGrant(command string, args []string) (any, error) {
	switch command {
	case "oauth-authorize-url":
		if len(args) == 5 {
			return webAuthorize(args[0], args[1], args[2], args[3], args[4])
		}
	case "oauth-exchange":
		if len(args) == 11 {
			return webExchange(args)
		}
	case "oauth-refresh":
		if len(args) == 5 && args[3] != "" {
			return webTokens(args[0], args[1], args[2], args[4], url.Values{"grant_type": {"refresh_token"}, "refresh_token": {args[3]}})
		}
	case "oauth-session-park":
		if len(args) == 4 {
			return parkSession(args[0], args[1], args[2], args[3])
		}
	case "oauth-session-callback":
		if len(args) == 2 {
			return sessionCallback(args[0], args[1]), nil
		}
	case "oauth-session-poll":
		if len(args) == 2 {
			return pollSession(args[0], args[1])
		}
	default:
		return dynamicGrant(command, args)
	}
	return nil, fmt.Errorf("missing arguments for %s", command)
}

type authorization struct {
	URL      string `json:"url"`
	Verifier string `json:"codeVerifier"`
	State    string `json:"state"`
}

func webAuthorize(endpoint, id, redirect, scopes, state string) (any, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.Fragment != "" || id == "" || redirect == "" {
		return nil, errors.New("invalid authorization endpoint, client ID or redirect URI")
	}
	verifier, err := generateCodeVerifier()
	if err != nil {
		return nil, err
	}
	if state == "" {
		state, err = generateCodeVerifier()
		if err != nil {
			return nil, err
		}
	}
	// Preserve existing provider parameters and the public URL parameter order.
	add := func(key, value string) {
		if u.RawQuery != "" {
			u.RawQuery += "&"
		}
		u.RawQuery += key + "=" + url.QueryEscape(value)
	}
	add("response_type", "code")
	add("client_id", id)
	add("redirect_uri", redirect)
	seen := map[string]bool{}
	var names []string
	for _, s := range strings.Fields(strings.ReplaceAll(scopes, ",", " ")) {
		if !seen[s] {
			names = append(names, s)
			seen[s] = true
		}
	}
	if len(names) > 0 {
		add("scope", strings.Join(names, " "))
	}
	add("state", state)
	add("code_challenge", generateCodeChallenge(verifier))
	add("code_challenge_method", "S256")
	return authorization{u.String(), verifier, state}, nil
}

type webToken struct {
	Access    string         `json:"accessToken"`
	Refresh   string         `json:"refreshToken"`
	ID        string         `json:"idToken"`
	Expires   *float64       `json:"expiresIn,omitempty"`
	Type      string         `json:"tokenType"`
	Principal map[string]any `json:"principal,omitempty"`
}

func webJSON(req *http.Request, name string, dest any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := oauthWebClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s request failed", name)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s endpoint returned %d: %s", name, resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || json.Unmarshal(data, dest) != nil {
		return fmt.Errorf("%s endpoint returned non-JSON response", name)
	}
	return nil
}

func webTokens(endpoint, id, secret, mode string, body url.Values) (*webToken, error) {
	if id == "" {
		return nil, errors.New("missing required --clientId")
	}
	body.Set("client_id", id)
	if secret != "" && mode != "basic" {
		body.Set("client_secret", secret)
	}
	req, err := http.NewRequest("POST", endpoint, strings.NewReader(body.Encode()))
	if err != nil {
		return nil, errors.New("invalid token endpoint")
	}
	if secret != "" && mode == "basic" {
		req.SetBasicAuth(id, secret)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var data struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		ID      string `json:"id_token"`
		Expires any    `json:"expires_in"`
		Type    string `json:"token_type"`
		Error   string `json:"error"`
	}
	if err := webJSON(req, "token", &data); err != nil {
		return nil, err
	}
	if data.Error != "" || data.Access == "" {
		return nil, errors.New("token endpoint did not return an access_token")
	}
	if data.Type == "" {
		data.Type = "Bearer"
	}
	t := &webToken{Access: data.Access, Refresh: data.Refresh, ID: data.ID, Type: data.Type}
	if n, ok := data.Expires.(float64); ok {
		t.Expires = &n
	}
	return t, nil
}

func webExchange(args []string) (any, error) {
	tokenURL, infoURL, id, secret := args[0], args[1], args[2], args[3]
	code, verifier, redirect, provider := args[4], args[5], args[6], args[7]
	if code == "" || verifier == "" || redirect == "" || infoURL == "" {
		return nil, errors.New("missing authorization code, verifier, redirect URI or userinfo URL")
	}
	var fields map[string]string
	if args[8] != "" && json.Unmarshal([]byte(args[8]), &fields) != nil {
		return nil, errors.New("--map is not valid JSON")
	}
	t, err := webTokens(tokenURL, id, secret, args[9], url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest("GET", infoURL, nil)
	if err != nil {
		return nil, errors.New("invalid userinfo endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+t.Access)
	var profile map[string]any
	if err := webJSON(req, "userinfo", &profile); err != nil {
		return nil, err
	}
	principal := map[string]any{}
	for source, target := range fields {
		if value, ok := profile[source]; ok {
			principal[target] = value
		}
	}
	for k, v := range profile {
		_, mapped := fields[k]
		_, assigned := principal[k]
		if !mapped && !assigned {
			principal[k] = v
		}
	}
	if provider != "" {
		principal["provider"] = provider
	}
	if args[10] == "true" {
		t.Principal = principal
		return t, nil
	}
	return principal, nil
}
