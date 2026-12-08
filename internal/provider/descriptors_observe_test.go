// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
)

type observeRoundTripper func(*http.Request) (*http.Response, error)

func (fn observeRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func observeDashboardValues() map[string]any {
	return map[string]any{
		"name": "application-health", "description": "Customer request health", "region": "eu-central-1",
		"time_range": "1h", "refresh": "30s", "folder_uid": "folder-one",
		"panels": []map[string]any{{
			"uid": "requests", "title": "Processor usage", "visual": "time_series", "signal": "cpu_utilization",
			"scope": "appspace", "resource_uid": "application-one", "unit": "requests/s",
			"position": map[string]any{"x": int64(0), "y": int64(0), "w": int64(12), "h": int64(6)},
			"options":  map[string]string{"legend": "bottom"},
		}},
		"variables": []map[string]any{{"name": "environment", "label": "Environment", "kind": "label", "options": []string{"production"}, "default": "production"}},
	}
}

func TestObserveDashboardDescriptorUsesVersionedProjectLifecycle(t *testing.T) {
	values := observeDashboardValues()
	if got := observeDashboardDescriptor.CreatePath("project-one", values); got != "/workspaces/project-one/observe/dashboard-library" {
		t.Fatalf("create path = %q", got)
	}
	if got := observeDashboardDescriptor.ReadPath("project-one", "dashboard-one"); got != "/workspaces/project-one/observe/dashboard-library/dashboard-one" {
		t.Fatalf("read path = %q", got)
	}
	if observeDashboardDescriptor.UpdateMethod != http.MethodPut {
		t.Fatalf("update method = %q", observeDashboardDescriptor.UpdateMethod)
	}
	create, err := observeDashboardDescriptor.CreateBody(values)
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := create["version"]; leaked || len(create) != 8 {
		t.Fatalf("unsafe create body: %#v", create)
	}
	values["version"] = int64(7)
	update, err := observeDashboardDescriptor.UpdateBody(values)
	if err != nil || update["expected_version"] != int64(7) {
		t.Fatalf("update body = %#v, %v", update, err)
	}
	delete(values, "version")
	if _, err := observeDashboardDescriptor.UpdateBody(values); err == nil {
		t.Fatal("update without authoritative version succeeded")
	}
}

func TestObserveDashboardDescriptorImportRefreshPreservesNestedDrift(t *testing.T) {
	api, err := client.New("https://api.example.test", "test-token", "", "provider-test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.HTTP.Transport = observeRoundTripper(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/workspaces/project-one/observe/dashboard-library/dashboard-one" {
			t.Errorf("unexpected refresh request %s %s", request.Method, request.URL.Path)
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: http.NoBody, Request: request}, nil
		}
		body := `{"data":{"uid":"dashboard-one","name":"application-health","description":"Customer request health","folder_uid":"folder-one","region":"eu-central-1","time_range":"1h","refresh":"30s","version":7,"panels":[{"uid":"requests","title":"Processor usage","visual":"time_series","signal":"cpu_utilization","scope":"appspace","resource_uid":"application-one","unit":"percent","position":{"x":0,"y":0,"w":12,"h":6},"options":{"legend":"bottom"}}],"variables":[{"name":"environment","label":"Environment","kind":"label","options":["production"],"default":"production"}]}}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})
	state, err := (&managedResource{descriptor: observeDashboardDescriptor, client: &configuredClient{Client: api}}).refreshState(context.Background(), "project-one", "dashboard-one")
	if err != nil {
		t.Fatal(err)
	}
	if state["version"] != float64(7) || len(state["panels"].([]any)) != 1 || len(state["variables"].([]any)) != 1 {
		t.Fatalf("refresh lost dashboard drift state: %#v", state)
	}
}
