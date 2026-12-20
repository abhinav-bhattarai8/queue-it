package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"text/template"
	"time"
)

type httpStepConfig struct {
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	TimeoutMs   int               `json:"timeout_ms,omitempty"`
	ResponseKey string            `json:"response_key,omitempty"`
}

type HTTPResponse struct {
	Status int `json:"status"`
	Body   any `json:"body"`
}

const maxHTTPResponseBytes = 1 << 20

// Execute an http action step
func executeHTTP(ctx context.Context, client *http.Client, cfgRaw, payloadRaw json.RawMessage) (json.RawMessage, error) {
	// unpack config and payload to structs
	var cfg httpStepConfig
	if err := json.Unmarshal(cfgRaw, &cfg); err != nil {
		return nil, fmt.Errorf("execute http, unmarshall config: %w", err)
	}

	var data map[string]any
	if len(payloadRaw) > 0 {
		if err := json.Unmarshal(payloadRaw, &data); err != nil {
			return nil, fmt.Errorf("execute http, unmarshall payload: %w", err)
		}
	}

	if data == nil {
		data = make(map[string]any)
	}

	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodPost
	}

	// fill url field with payload value
	urlStr, err := renderTextTemplate("url", cfg.URL, data)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(urlStr) == "" {
		return nil, fmt.Errorf("execute http: missing url")
	}

	// fill body field with payload value
	// get and head requests don't have body
	var bodyReader io.Reader
	if cfg.Body != "" && method != http.MethodGet && method != http.MethodHead {
		bodyStr, err := renderTextTemplate("body", cfg.Body, data)
		if err != nil {
			return nil, err
		}
		bodyReader = strings.NewReader(bodyStr)
	}

	// if timeout specified in config, wrap parent context into a child req context
	// that cancels after timeout period
	reqCtx := ctx
	if cfg.TimeoutMs > 0 {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, time.Duration(cfg.TimeoutMs)*time.Millisecond)
		defer cancel()
	}

	// build an http request
	req, err := http.NewRequestWithContext(reqCtx, method, urlStr, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("execute http, build request: %w", err)
	}

	// loop through header, render template and fill fields,
	// then attach it to the request
	for k, v := range cfg.Headers {
		renderedVal, err := renderTextTemplate("header-"+k, v, data)
		if err != nil {
			return nil, err
		}
		req.Header.Set(k, renderedVal)
	}

	// default client if not specified, fire the http request
	if client == nil {
		client = http.DefaultClient
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute http, request failed: %w", err)
	}
	defer resp.Body.Close()

	// cap reading at 1MB
	limitedBody, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("execute http, read response: %w", err)
	}

	// treat certain status codes as errors
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("http step, unexpected status %d: %s", resp.StatusCode, string(limitedBody))
	}

	// save response into payload and return. marshal as raw json when return
	key := strings.TrimSpace(cfg.ResponseKey)
	if key == "" {
		return payloadRaw, nil
	}

	var parsedBody any
	if err := json.Unmarshal(limitedBody, &parsedBody); err != nil {
		parsedBody = string(limitedBody)
	}

	data[key] = HTTPResponse{
		Status: resp.StatusCode,
		Body:   parsedBody,
	}

	out, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("execute http, marshal updated payload: %w", err)
	}

	return out, nil
}

// Helper function to fill raw config fields with payload data
func renderTextTemplate(name, raw string, data any) (string, error) {
	// create a new template, throw error if keys are missing
	tmpl, err := template.New(name).Option("missingkey=error").Parse(raw)
	if err != nil {
		return "", fmt.Errorf("execute http, parse %s template: %w", name, err)
	}

	// store filled template in buffer, convert to string
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute http, render %s template: %w", name, err)
	}
	return buf.String(), nil
}
