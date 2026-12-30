package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestQuotaSession(t *testing.T) {
	var mu sync.Mutex
	var record parkedGrant
	var reservation string
	commits, deletes := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/object" {
			if r.Header.Get("Authorization") != "" {
				t.Error("leaked sync credentials")
			}
			if r.Method == "PUT" {
				if r.Header.Get("If-None-Match") != "*" {
					t.Error("missing signed header")
				}
				json.NewDecoder(r.Body).Decode(&record)
			} else {
				json.NewEncoder(w).Encode(record)
			}
			return
		}
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing bearer")
		}
		var req struct {
			Operations []struct {
				Method, Path, IfMatch string
				Quota                 struct{ RequestID string }
			}
			RequestID          string
			ExpectedGeneration int
		}
		json.NewDecoder(r.Body).Decode(&req)
		switch r.URL.Path {
		case "/v1/sync/urls":
			op := req.Operations[0]
			if op.Path != "state/oauth-sessions/abcdefghijklmnop.json" {
				t.Error(op.Path)
			}
			if op.Method == "PUT" {
				reservation = op.Quota.RequestID
				if reservation == "" || op.IfMatch != "none" {
					t.Error("missing reservation")
				}
			}
			fmt.Fprintf(w, `{"urls":[{"path":%q,"method":%q,"url":"http://%s/object","headers":{"If-None-Match":"*"},"quotaGeneration":4}],"quotaReservations":[{"path":%q,"method":"PUT","reservation":{"logicalPath":%q,"requestId":%q,"expectedGeneration":-1}}]}`, op.Path, op.Method, r.Host, op.Path, op.Path, reservation)
		case "/v1/sync/commit":
			if req.RequestID != reservation || req.ExpectedGeneration != -1 {
				t.Error("incorrect commit")
			}
			commits++
			if commits == 1 {
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, `{"committed":true}`)
		case "/v1/sync/delete":
			if req.ExpectedGeneration != 4 {
				t.Error("wrong generation")
			}
			deletes++
			fmt.Fprintf(w, `{"deleted":%t}`, deletes == 1)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("CLOUD_SYNC_URL", server.URL+"/v1/sync/urls")
	t.Setenv("CLOUD_SYNC_TOKEN", "test")
	t.Setenv("AUX4_CLOUD_API_URL", "")
	t.Setenv("CLOUD_VM_STORAGE_QUOTA_ENABLED", "true")
	const id = "abcdefghijklmnop"
	if _, err := parkSession(id, "code", "", ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OAUTH_BROKER_QUIESCE_NEW_SESSIONS", "true")
	if _, err := parkSession(id, "code", "", ""); err == nil {
		t.Fatal("quiesce bypass")
	}
	for _, want := range []string{"ready", "pending"} {
		v, err := pollSession(id, "")
		if err != nil || v.(sessionResult).Status != want {
			t.Fatal(v, err)
		}
	}
}
