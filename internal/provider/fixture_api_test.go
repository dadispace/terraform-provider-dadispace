// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fixtureAPI is a recorded-behaviour DadiSpace API for lifecycle tests: it
// stores Project-scoped objects per collection, answers with the public
// {success,data} envelope, emits succeeded operations for asynchronous
// families, never echoes write-only material, and records every request.
type fixtureAPI struct {
	t        *testing.T
	mu       sync.Mutex
	next     int
	objects  map[string]map[string]any // collection/id -> object
	async    map[string]bool           // collection -> operation responses
	idField  map[string]string         // collection -> "id" or "uid"
	writeOnl map[string]bool
	requests []fixtureRequest
}

type fixtureRequest struct {
	Method, Path string
	Body         map[string]any
}

func newFixtureAPI(t *testing.T) (*fixtureAPI, *httptest.Server) {
	api := &fixtureAPI{t: t, objects: map[string]map[string]any{}, async: map[string]bool{}, idField: map[string]string{},
		writeOnl: map[string]bool{"secret": true, "key_pem": true, "webhook_url": true, "bot_token": true, "estimate_receipt": true, "estimate_option_code": true}}
	server := httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(server.Close)
	return api, server
}

func (f *fixtureAPI) collection(path string, idField string, async bool) {
	f.idField[path], f.async[path] = idField, async
}

func (f *fixtureAPI) write(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": status < 300, "data": data, "message": http.StatusText(status)})
}

func (f *fixtureAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body := map[string]any{}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	f.requests = append(f.requests, fixtureRequest{Method: r.Method, Path: r.URL.Path, Body: body})
	const prefix = "/api/v1/workspaces/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		f.write(w, http.StatusNotFound, nil)
		return
	}
	rest := strings.SplitN(strings.TrimPrefix(r.URL.Path, prefix), "/", 2)
	if len(rest) != 2 {
		f.write(w, http.StatusNotFound, nil)
		return
	}
	resource := "/" + rest[1]
	if strings.HasPrefix(resource, "/operations/") {
		id := strings.TrimPrefix(resource, "/operations/")
		f.write(w, http.StatusOK, map[string]any{"id": id, "status": "succeeded", "resource_id": strings.TrimPrefix(id, "op-")})
		return
	}
	for collection, idField := range f.idField {
		if resource == collection && r.Method == http.MethodPost {
			f.next++
			id := fmt.Sprintf("%d", f.next)
			if idField == "uid" {
				id = fmt.Sprintf("00000000-0000-4000-8000-%012d", f.next)
			}
			object := map[string]any{idField: id, "desired_generation": 1, "observed_generation": 1, "status": "ready"}
			f.merge(object, body)
			f.objects[collection+"/"+id] = object
			f.respond(w, collection, id, object)
			return
		}
		if !strings.HasPrefix(resource, collection+"/") {
			continue
		}
		id, suffix, _ := strings.Cut(strings.TrimPrefix(resource, collection+"/"), "/")
		object, found := f.objects[collection+"/"+id]
		if !found {
			f.write(w, http.StatusNotFound, nil)
			return
		}
		switch {
		case suffix == "resource-labels" || suffix == "protection":
			f.merge(object, body)
			f.write(w, http.StatusOK, object)
		case r.Method == http.MethodGet:
			f.write(w, http.StatusOK, object)
		case r.Method == http.MethodPut || r.Method == http.MethodPatch:
			f.merge(object, body)
			object["desired_generation"] = asInt64(object["desired_generation"]) + 1
			object["observed_generation"] = object["desired_generation"]
			f.respond(w, collection, id, object)
		case r.Method == http.MethodDelete:
			delete(f.objects, collection+"/"+id)
			f.respond(w, collection, id, map[string]any{})
		}
		return
	}
	f.write(w, http.StatusNotFound, nil)
}

func (f *fixtureAPI) merge(object, body map[string]any) {
	for key, value := range body {
		if !f.writeOnl[key] && key != "expected_generation" {
			object[key] = value
		}
	}
}

func (f *fixtureAPI) respond(w http.ResponseWriter, collection, id string, object map[string]any) {
	if f.async[collection] {
		f.write(w, http.StatusAccepted, map[string]any{"id": "op-" + id, "status": "queued", "resource_id": id})
		return
	}
	f.write(w, http.StatusOK, object)
}

// lastBody returns the most recent request body for method whose path contains fragment.
func (f *fixtureAPI) lastBody(method, fragment string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for index := len(f.requests) - 1; index >= 0; index-- {
		path := f.requests[index].Path
		governance := strings.HasSuffix(path, "/resource-labels") || strings.HasSuffix(path, "/protection")
		if f.requests[index].Method == method && strings.Contains(path, fragment) && (!governance || strings.Contains(fragment, "/resource-labels") || strings.Contains(fragment, "/protection")) {
			return f.requests[index].Body
		}
	}
	return nil
}
