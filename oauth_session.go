package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const sessionTTL = 10 * time.Minute

var sessionID = regexp.MustCompile("^[A-Za-z0-9_-]{16,200}$")

type parkedGrant struct {
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
	TS    int64  `json:"ts"`
}
type sessionResult struct {
	Status string `json:"status"`
	Code   string `json:"code,omitempty"`
	Error  string `json:"error,omitempty"`
}

func sessionPath(id, dir string) (string, bool, error) {
	if !sessionID.MatchString(id) {
		return "", false, errors.New("invalid session id")
	}
	if os.Getenv("CLOUD_SYNC_URL") != "" && os.Getenv("CLOUD_SYNC_TOKEN") != "" {
		prefix := os.Getenv("OAUTH_SESSION_PREFIX")
		if quotaEnabled() {
			prefix = "state/oauth-sessions"
		}
		if prefix == "" {
			prefix = "oauth-sessions"
		}
		return prefix + "/" + id + ".json", true, nil
	}
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "oauth-sessions")
	}
	return filepath.Join(dir, id+".json"), false, nil
}

func parkSession(id, code, reason, dir string) (any, error) {
	if os.Getenv("OAUTH_BROKER_QUIESCE_NEW_SESSIONS") == "true" {
		if os.Getenv("AUX4_CLOUD_SCOPE") != "aux4" || os.Getenv("AUX4_CLOUD_MACHINE") != "oauth-broker" {
			return nil, errors.New("OAuth broker quiesce binding is invalid")
		}
		return nil, errors.New("OAuth broker is quiesced; new sessions are temporarily disabled")
	}
	path, shared, err := sessionPath(id, dir)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		code = ""
	} else if code == "" {
		return nil, errors.New("no code or error to park")
	}
	data, _ := json.Marshal(parkedGrant{code, reason, time.Now().UnixMilli()})
	if shared {
		_, err = syncSession("PUT", path, data)
	} else {
		err = writeSession(path, data)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to park session: %w", err)
	}
	return sessionResult{Status: "parked"}, nil
}

func writeSession(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") || !sessionID.MatchString(strings.TrimSuffix(e.Name(), ".json")) {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > sessionTTL {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	tmp, err := os.CreateTemp(dir, ".park-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

func pollSession(id, dir string) (any, error) {
	path, shared, err := sessionPath(id, dir)
	if err != nil {
		return nil, err
	}
	pending := sessionResult{Status: "pending"}
	var data []byte
	if shared {
		data, err = syncSession("GET", path, nil)
	} else {
		// Claim the record before reading so two local pollers cannot both win.
		claim, err := os.MkdirTemp(filepath.Dir(path), ".claim-*")
		if err != nil {
			return pending, nil
		}
		defer os.Remove(claim)
		file := filepath.Join(claim, "grant")
		if os.Rename(path, file) != nil {
			return pending, nil
		}
		defer os.Remove(file)
		data, err = os.ReadFile(file)
		if err != nil {
			return pending, nil
		}
	}
	var grant parkedGrant
	if err != nil || json.Unmarshal(data, &grant) != nil {
		return pending, nil
	}
	if shared && !quotaEnabled() {
		_, _ = syncSession("DELETE", path, nil)
	}
	if grant.TS == 0 || time.Since(time.UnixMilli(grant.TS)) > sessionTTL {
		return sessionResult{Status: "expired"}, nil
	}
	if grant.Error != "" {
		return sessionResult{Status: "error", Error: grant.Error}, nil
	}
	if grant.Code == "" {
		return pending, nil
	}
	return sessionResult{Status: "ready", Code: grant.Code}, nil
}

// Dynamic grants from oauth begin use 32 random bytes encoded as hex.
// The namespace is configured by the route, never taken from the query.
var callbackState = regexp.MustCompile("^[a-f0-9]{64}$")
var callbackNamespace = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
var callbackCode = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]*$")

func sessionCallback(namespace, query string) any {
	response := map[string]any{
		"statusCode": 400,
		"headers":    map[string]string{"Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store", "Referrer-Policy": "no-referrer"},
		"body":       "Invalid or unavailable authorization.",
	}
	var q struct{ State, Code, Error string }
	if !callbackNamespace.MatchString(namespace) || json.Unmarshal([]byte(query), &q) != nil || !callbackState.MatchString(q.State) {
		return response
	}
	title, message := "Approval received", "Return to aux4 to finish signing in."
	if q.Error != "" {
		q.Error = "access_denied"
		title, message = "Authorization declined", "Return to aux4 if you want to try again."
	} else if len(q.Code) > 2048 || !callbackCode.MatchString(q.Code) {
		return response
	}
	root := os.Getenv("CLOUD_STATE_DIR")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return response
		}
		root = filepath.Join(home, ".oauth")
	}
	if _, err := parkSession(namespace+"_"+q.State, q.Code, q.Error, filepath.Join(root, namespace+"-sessions")); err != nil {
		return response
	}
	response["statusCode"] = 200
	var page strings.Builder
	renderResult(&page, title, message, q.Error == "")
	headers := response["headers"].(map[string]string)
	headers["Content-Type"] = "text/html; charset=utf-8"
	headers["Content-Security-Policy"] = "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"
	headers["X-Content-Type-Options"] = "nosniff"
	response["body"] = page.String()
	return response
}
