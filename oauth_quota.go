package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

func quotaEnabled() bool { return os.Getenv("CLOUD_VM_STORAGE_QUOTA_ENABLED") == "true" }

type syncGrant struct {
	URLs []struct {
		Method, Path, URL string
		Headers           map[string]string
		QuotaGeneration   *int64
	}
	QuotaReservations []struct {
		Method, Path string
		Reservation  struct {
			RequestID, LogicalPath string
			ExpectedGeneration     *int64
		}
	}
}

// Only control-plane requests carry the VM bearer token.
func syncPost(route string, payload any, out any) error {
	endpoint := os.Getenv("CLOUD_SYNC_URL")
	if route != "" {
		base := strings.TrimRight(os.Getenv("AUX4_CLOUD_API_URL"), "/")
		if base == "" {
			var ok bool
			base, ok = strings.CutSuffix(endpoint, "/v1/sync/urls")
			if !ok {
				return errors.New("missing control-plane URL")
			}
		}
		endpoint = base + "/v1/sync/" + route
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		retry := route == "commit" && attempt == 0
		req, err := http.NewRequest("POST", endpoint, bytes.NewReader(body))
		if err != nil {
			return errors.New("invalid sync URL")
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("CLOUD_SYNC_TOKEN"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := oauthWebClient.Do(req)
		if err != nil {
			if retry {
				continue
			}
			return errors.New("sync request failed")
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if retry && resp.StatusCode >= 500 {
			continue
		}
		if resp.StatusCode/100 != 2 {
			return fmt.Errorf("sync failed: HTTP %d", resp.StatusCode)
		}
		if err == nil && json.Valid(data) {
			return json.Unmarshal(data, out)
		}
		if !retry {
			break
		}
	}
	return errors.New("invalid sync response")
}

func syncSession(method, path string, body []byte) ([]byte, error) {
	op := map[string]any{"method": method, "path": path}
	var commit map[string]any
	quota := quotaEnabled()
	if quota && method == "PUT" {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		commit = map[string]any{"requestId": hex.EncodeToString(nonce[:]), "sizeBytes": len(body), "checksum": fmt.Sprintf("%x", sha256.Sum256(body))}
		op["quota"] = commit
		op["ifMatch"] = "none"
	}
	var grant syncGrant
	if err := syncPost("", map[string]any{"operations": []any{op}}, &grant); err != nil {
		return nil, err
	}
	if commit != nil {
		valid := false
		for _, r := range grant.QuotaReservations {
			v := r.Reservation
			if r.Path == path && r.Method == method && v.RequestID == commit["requestId"] && v.LogicalPath == path && v.ExpectedGeneration != nil {
				valid = true
				break
			}
		}
		if !valid {
			return nil, errors.New("missing session reservation")
		}
	}
	for _, entry := range grant.URLs {
		if entry.Path != path || entry.Method != method {
			continue
		}
		req, err := http.NewRequest(method, entry.URL, bytes.NewReader(body))
		if err != nil {
			return nil, errors.New("invalid storage URL")
		}
		if method == "PUT" && !quota {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range entry.Headers {
			req.Header.Set(k, v)
		}
		resp, err := oauthWebClient.Do(req)
		if err != nil {
			return nil, errors.New("session storage request failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return nil, fmt.Errorf("session %s failed: HTTP %d", method, resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return nil, err
		}
		if commit != nil {
			commit["logicalPath"] = path
			commit["expectedGeneration"] = -1
			var ack struct{ Committed bool }
			if err := syncPost("commit", commit, &ack); err != nil {
				return nil, err
			}
			if !ack.Committed {
				return nil, errors.New("session commit not acknowledged")
			}
		}
		if quota && method == "GET" {
			// Only the poller that consumes this exact generation may return a code.
			var ack struct{ Deleted bool }
			if entry.QuotaGeneration == nil || !json.Valid(data) || syncPost("delete", map[string]any{"logicalPath": path, "expectedGeneration": *entry.QuotaGeneration}, &ack) != nil || !ack.Deleted {
				return nil, errors.New("session not claimed")
			}
		}
		return data, nil
	}
	return nil, fmt.Errorf("mint did not return a %s url", method)
}
