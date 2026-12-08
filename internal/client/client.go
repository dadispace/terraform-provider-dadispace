// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	Endpoint       string
	Token          string
	DefaultProject string
	UserAgent      string
	HTTP           *http.Client
	PollInterval   time.Duration
	MaxRetries     int
}

type APIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("DadiSpace API returned HTTP %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("DadiSpace API returned HTTP %d (%s): %s", e.StatusCode, e.Code, e.Message)
}

func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

type envelope struct {
	Data    json.RawMessage `json:"data"`
	Error   json.RawMessage `json:"error"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
}

type errorEnvelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Error   string `json:"error"`
}

func New(endpoint, token, defaultProject, userAgent string, timeout time.Duration) (*Client, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		return nil, errors.New("DadiSpace endpoint is required")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("DadiSpace endpoint must be an absolute HTTP(S) URL")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("DadiSpace API token is required")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{
		Endpoint:       endpoint,
		Token:          strings.TrimSpace(token),
		DefaultProject: strings.TrimSpace(defaultProject),
		UserAgent:      userAgent,
		HTTP:           &http.Client{Timeout: timeout},
		PollInterval:   2 * time.Second,
		MaxRetries:     6,
	}, nil
}

func (c *Client) Project(configured string) (string, error) {
	if value := strings.TrimSpace(configured); value != "" {
		return value, nil
	}
	if c.DefaultProject != "" {
		return c.DefaultProject, nil
	}
	return "", errors.New("project_id is required when the provider has no default_project")
}

func (c *Client) Do(ctx context.Context, method, path string, body any, idempotencyKey string, out any) error {
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode DadiSpace request: %w", err)
		}
	}

	attempts := c.MaxRetries + 1
	if attempts < 1 {
		attempts = 1
	}
	for attempt := 0; attempt < attempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.Endpoint+"/api/v1"+path, bytes.NewReader(encoded))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.UserAgent)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}

		response, callErr := c.HTTP.Do(req)
		if callErr != nil {
			if attempt+1 < attempts && retryableMethod(method, idempotencyKey) {
				if err := waitForRetry(ctx, attempt, ""); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("call DadiSpace API: %w", callErr)
		}
		payload, readErr := io.ReadAll(io.LimitReader(response.Body, 8<<20))
		_ = response.Body.Close()
		if readErr != nil {
			return fmt.Errorf("read DadiSpace response: %w", readErr)
		}
		if retryableStatus(response.StatusCode) && attempt+1 < attempts && retryableMethod(method, idempotencyKey) {
			if err := waitForRetry(ctx, attempt, response.Header.Get("Retry-After")); err != nil {
				return err
			}
			continue
		}
		return decodeResponse(response.StatusCode, payload, out)
	}
	return errors.New("DadiSpace API retry budget exhausted")
}

func decodeResponse(statusCode int, payload []byte, out any) error {
	var wrapped envelope
	_ = json.Unmarshal(payload, &wrapped)
	if statusCode < 200 || statusCode >= 300 {
		message := wrapped.Message
		code := wrapped.Code
		if len(wrapped.Error) > 0 && string(wrapped.Error) != "null" {
			var nested errorEnvelope
			if json.Unmarshal(wrapped.Error, &nested) == nil {
				if code == "" {
					code = nested.Code
				}
				if message == "" {
					message = nested.Message
				}
				if message == "" {
					message = nested.Error
				}
			} else {
				var plain string
				if json.Unmarshal(wrapped.Error, &plain) == nil && message == "" {
					message = plain
				}
			}
		}
		if message == "" {
			message = strings.TrimSpace(string(payload))
		}
		return &APIError{StatusCode: statusCode, Code: code, Message: message}
	}
	if out == nil || statusCode == http.StatusNoContent {
		return nil
	}
	data := wrapped.Data
	if len(data) == 0 || string(data) == "null" {
		data = payload
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode DadiSpace response: %w", err)
	}
	return nil
}

func retryableMethod(method, idempotencyKey string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return idempotencyKey != ""
	default:
		return false
	}
}

func retryableStatus(status int) bool {
	return status == http.StatusTooManyRequests ||
		status == http.StatusBadGateway ||
		status == http.StatusServiceUnavailable ||
		status == http.StatusGatewayTimeout
}

func waitForRetry(ctx context.Context, attempt int, retryAfter string) error {
	// 0.5 s, 1 s, 2 s, 4 s, 8 s, 15 s: about 30 s, enough to ride out a rolling deploy.
	delay := min(time.Duration(1<<min(attempt, 5))*500*time.Millisecond, 15*time.Second)
	if seconds, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && seconds >= 0 {
		delay = time.Duration(seconds) * time.Second
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func Escape(value string) string { return url.PathEscape(strings.TrimSpace(value)) }

// ProjectCollectionPath maps Terraform's customer-facing Project terminology to
// the stable backend compatibility route. DadiSpace intentionally retains
// "workspace" in its internal API/model contract during the Project migration.
func ProjectCollectionPath() string { return "/workspaces" }

func ProjectPath(project string) string {
	return ProjectCollectionPath() + "/" + Escape(project)
}

func StringID(value any) string {
	switch item := value.(type) {
	case string:
		return item
	case json.Number:
		return item.String()
	case float64:
		return strconv.FormatInt(int64(item), 10)
	case int:
		return strconv.Itoa(item)
	case int64:
		return strconv.FormatInt(item, 10)
	default:
		return fmt.Sprint(item)
	}
}

type Operation struct {
	ID           string `json:"id"`
	ResourceID   string `json:"resource_id"`
	Status       string `json:"status"`
	ErrorCode    string `json:"error_code"`
	ErrorMessage string `json:"error_message"`
	Message      string `json:"message"`
}

func (c *Client) WaitOperation(ctx context.Context, project string, operation Operation) (string, error) {
	if operation.ID == "" {
		return operation.ResourceID, nil
	}
	path := ProjectPath(project) + "/operations/" + Escape(operation.ID)
	for {
		var current Operation
		if err := c.Do(ctx, http.MethodGet, path, nil, "", &current); err != nil {
			// A rolling deploy can make the API briefly unavailable; keep
			// polling the durable operation until the caller's deadline.
			if !transientPollError(ctx, err) {
				return "", err
			}
		}
		switch strings.ToLower(current.Status) {
		case "succeeded", "success", "completed":
			if current.ResourceID != "" {
				return current.ResourceID, nil
			}
			return operation.ResourceID, nil
		case "failed", "cancelled", "canceled":
			message := current.ErrorMessage
			if message == "" {
				message = current.Message
			}
			return "", fmt.Errorf("DadiSpace operation %s failed (%s): %s", current.ID, current.ErrorCode, message)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(c.PollInterval):
		}
	}
}

// transientPollError reports whether a failed status poll should simply be
// repeated: the retry budget of one request ran out on 429/502/503/504 or a
// transport error while the operation deadline still allows waiting.
func transientPollError(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return retryableStatus(apiErr.StatusCode)
	}
	return strings.HasPrefix(err.Error(), "call DadiSpace API:")
}

func (c *Client) WaitDeleted(ctx context.Context, path string) error {
	for {
		var ignored map[string]any
		err := c.Do(ctx, http.MethodGet, path, nil, "", &ignored)
		if IsNotFound(err) {
			return nil
		}
		if err != nil && !transientPollError(ctx, err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.PollInterval):
		}
	}
}
