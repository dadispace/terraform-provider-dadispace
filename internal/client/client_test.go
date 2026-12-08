// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	api, err := New(server.URL, "test-token", "project-1", "provider-test", time.Second)
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	api.PollInterval = time.Millisecond
	return api
}

func TestDoDecodesEnvelopeAndHeaders(t *testing.T) {
	t.Parallel()
	api := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/workspaces" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing bearer token")
		}
		if r.Header.Get("User-Agent") != "provider-test" {
			t.Error("missing provider user agent")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]any{"uid": "project-uid"},
		})
	}))
	var result map[string]any
	if err := api.Do(context.Background(), http.MethodGet, ProjectCollectionPath(), nil, "", &result); err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if result["uid"] != "project-uid" {
		t.Fatalf("unexpected response: %#v", result)
	}
}

func TestDoRetriesIdempotentMutation(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	api := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := attempts.Add(1)
		if r.Header.Get("Idempotency-Key") != "request-1" {
			t.Error("idempotency key was not preserved")
		}
		if current < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"id": "operation-1", "status": "queued"},
		})
	}))
	var operation Operation
	if err := api.Do(context.Background(), http.MethodPost, ProjectPath("project-1")+"/compute/instances", map[string]any{"name": "vm"}, "request-1", &operation); err != nil {
		t.Fatalf("mutation failed: %v", err)
	}
	if attempts.Load() != 3 || operation.ID != "operation-1" {
		t.Fatalf("unexpected retry result: attempts=%d operation=%#v", attempts.Load(), operation)
	}
}

func TestDoDoesNotRetryUnsafeMutation(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	api := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	err := api.Do(context.Background(), http.MethodPost, ProjectCollectionPath(), map[string]any{"name": "project"}, "", nil)
	if err == nil {
		t.Fatal("expected API error")
	}
	if attempts.Load() != 1 {
		t.Fatalf("unsafe request was retried %d times", attempts.Load())
	}
}

func TestDoDecodesStructuredAPIError(t *testing.T) {
	t.Parallel()
	api := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"error": map[string]any{
				"status_code": 503,
				"code":        "REGION_UNAVAILABLE",
				"message":     "The selected region is temporarily unavailable.",
			},
		})
	}))
	api.MaxRetries = 0
	err := api.Do(context.Background(), http.MethodGet, "/regions/local", nil, "", nil)
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected APIError, got %T: %v", err, err)
	}
	if apiErr.Code != "REGION_UNAVAILABLE" || apiErr.Message != "The selected region is temporarily unavailable." {
		t.Fatalf("unexpected API error: %#v", apiErr)
	}
}

func TestWaitOperationReturnsResource(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	api := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/workspaces/project-1/operations/operation-1" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		status := "running"
		resourceID := ""
		if reads.Add(1) == 2 {
			status = "succeeded"
			resourceID = "resource-1"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"id":          "operation-1",
				"status":      status,
				"resource_id": resourceID,
			},
		})
	}))
	id, err := api.WaitOperation(context.Background(), "project-1", Operation{ID: "operation-1"})
	if err != nil {
		t.Fatalf("wait failed: %v", err)
	}
	if id != "resource-1" {
		t.Fatalf("unexpected resource id: %q", id)
	}
}

func TestNewRejectsInvalidConfiguration(t *testing.T) {
	t.Parallel()
	for name, values := range map[string][2]string{
		"missing endpoint":  {"", "token"},
		"relative endpoint": {"/api", "token"},
		"missing token":     {"https://api.example.test", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := New(values[0], values[1], "", "test", time.Second); err == nil {
				t.Fatal("expected configuration error")
			}
		})
	}
}

func TestWaitOperationOutlastsATransientOutage(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	api := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Ten consecutive 503s; each poll is a single request here.
		if reads.Add(1) <= 10 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("<html>503 Service Unavailable</html>"))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": "operation-1", "status": "succeeded", "resource_id": "resource-1"}})
	}))
	api.PollInterval, api.MaxRetries = time.Millisecond, 0
	id, err := api.WaitOperation(context.Background(), "project-1", Operation{ID: "operation-1"})
	if err != nil || id != "resource-1" {
		t.Fatalf("wait did not survive a transient outage: %q %v", id, err)
	}
}

func TestWaitOperationStopsOnPermanentErrorAndDeadline(t *testing.T) {
	t.Parallel()
	api := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":"FORBIDDEN","message":"denied"}}`))
	}))
	if _, err := api.WaitOperation(context.Background(), "project-1", Operation{ID: "operation-1"}); err == nil {
		t.Fatal("permanent error was retried")
	}
	down := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	down.PollInterval, down.MaxRetries = time.Millisecond, 0
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := down.WaitOperation(ctx, "project-1", Operation{ID: "operation-1"}); err == nil {
		t.Fatal("outage longer than the deadline did not fail")
	}
}
