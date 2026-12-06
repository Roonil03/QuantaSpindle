package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testRunBody = `{"paths":2,"steps":3,"seed":"18446744073709551615","initialPrice":100,"drift":0.05,"volatility":0.2,"backend":"cpu"}`

func TestRunEndpointRejectsInvalidRequests(t *testing.T) {
	const host = "127.0.0.1:8000"
	handler := newHandler(host, func(context.Context, runInput) (runResult, error) {
		t.Error("invalid request reached simulation")
		return runResult{}, nil
	})
	for _, tc := range []struct {
		name, method, host, origin, site, contentType, body string
		status                                              int
	}{
		{"method", "GET", host, "", "", "", "", http.StatusMethodNotAllowed},
		{"preflight", "OPTIONS", host, "https://example.com", "cross-site", "", "", http.StatusMethodNotAllowed},
		{"host", "POST", "example.com", "", "", "application/json", testRunBody, http.StatusForbidden},
		{"origin", "POST", host, "http://127.0.0.1:9000", "", "application/json", testRunBody, http.StatusForbidden},
		{"opaque origin", "POST", host, "null", "", "application/json", testRunBody, http.StatusForbidden},
		{"fetch site", "POST", host, "", "cross-site", "application/json", testRunBody, http.StatusForbidden},
		{"content type", "POST", host, "", "", "text/plain", testRunBody, http.StatusUnsupportedMediaType},
		{"null", "POST", host, "", "", "application/json", "null", http.StatusBadRequest},
		{"unknown field", "POST", host, "", "", "application/json", `{"extra":true}`, http.StatusBadRequest},
		{"extra object", "POST", host, "", "", "application/json", testRunBody + "{}", http.StatusBadRequest},
		{"malformed", "POST", host, "", "", "application/json", `{`, http.StatusBadRequest},
		{"large body", "POST", host, "", "", "application/json", testRunBody + strings.Repeat(" ", maxRunBody), http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://"+tc.host+"/api/run", strings.NewReader(tc.body))
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			req.Header.Set("Sec-Fetch-Site", tc.site)
			req.Header.Set("Content-Type", tc.contentType)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d. Body: %s", response.Code, tc.status, response.Body)
			}
			if response.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatal("response permits cross-origin access")
			}
			if got := response.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
			var result struct{ Error string }
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Error == "" {
				t.Fatalf("invalid JSON error: %s (%v)", response.Body, err)
			}
		})
	}
}

func TestStaticAssetRevalidation(t *testing.T) {
	const host = "127.0.0.1:8000"
	handler := newHandler(host, nil)
	for _, asset := range []struct {
		path        string
		contentType string
		content     string
	}{
		{"/", "text/html; charset=utf-8", indexHTML},
		{"/styles.css", "text/css; charset=utf-8", stylesCSS},
		{"/app.js", "text/javascript; charset=utf-8", appJS},
		{"/terrain.svg", "image/svg+xml", terrainSVG},
		{"/favicon.svg", "image/svg+xml", faviconSVG},
	} {
		t.Run(asset.path, func(t *testing.T) {
			request := func(method, etag string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, "http://"+host+asset.path, nil)
				if etag != "" {
					req.Header.Set("If-None-Match", etag)
				}
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, req)
				if got := response.Header().Get("Cache-Control"); got != "private, no-cache" {
					t.Errorf("Cache-Control = %q, want private, no-cache", got)
				}
				return response
			}

			response := request(http.MethodGet, `"old-asset"`)
			etag := response.Header().Get("ETag")
			if response.Code != http.StatusOK || etag == "" || response.Body.String() != asset.content || response.Header().Get("Content-Type") != asset.contentType {
				t.Fatalf("initial GET returned %d, ETag %q, Content-Type %q, and %d bytes", response.Code, etag, response.Header().Get("Content-Type"), response.Body.Len())
			}
			cached := request(http.MethodGet, etag)
			if cached.Code != http.StatusNotModified || cached.Header().Get("ETag") != etag || cached.Body.Len() != 0 {
				t.Errorf("conditional GET returned %d, ETag %q, and %d bytes", cached.Code, cached.Header().Get("ETag"), cached.Body.Len())
			}
			head := request(http.MethodHead, "")
			if head.Code != http.StatusOK || head.Header().Get("ETag") != etag || head.Header().Get("Content-Length") != response.Header().Get("Content-Length") || head.Body.Len() != 0 {
				t.Errorf("HEAD returned %d, ETag %q, Content-Length %q, and %d bytes", head.Code, head.Header().Get("ETag"), head.Header().Get("Content-Length"), head.Body.Len())
			}
		})
	}
}

func TestRunEndpointReportsSimulationErrors(t *testing.T) {
	const host = "127.0.0.1:8000"
	for _, tc := range []struct {
		err    error
		status int
	}{
		{fmt.Errorf("%w: invalid seed", errInvalidInput), http.StatusBadRequest},
		{errors.New("backend failed"), http.StatusInternalServerError},
	} {
		handler := newHandler(host, func(_ context.Context, input runInput) (runResult, error) {
			if input.Seed != "18446744073709551615" {
				t.Errorf("seed = %q", input.Seed)
			}
			return runResult{}, tc.err
		})
		req := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/run", strings.NewReader(testRunBody))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("Origin", "http://"+host)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.err.Error()) {
			t.Errorf("status = %d, want %d. Body: %s", response.Code, tc.status, response.Body)
		}
	}
}

func TestRunEndpointReleasesSlotAfterClientAbort(t *testing.T) {
	started := make(chan struct{})
	finished := make(chan struct{})
	server := httptest.NewUnstartedServer(nil)
	handler := newHandler(server.Listener.Addr().String(), func(ctx context.Context, input runInput) (runResult, error) {
		if input.Paths == 2 {
			close(started)
			<-ctx.Done()
			return runResult{}, ctx.Err()
		}
		return runResult{}, nil
	})
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r)
		if r.URL.RawQuery == "slow" {
			close(finished)
		}
	})
	server.Start()
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	slowCtx, abort := context.WithCancel(ctx)
	defer abort()
	post := func(ctx context.Context, query, body string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/run"+query, strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		return client.Do(req)
	}
	first := make(chan error, 1)
	go func() {
		response, err := post(slowCtx, "?slow", testRunBody)
		if response != nil {
			response.Body.Close()
		}
		first <- err
	}()
	select {
	case <-started:
	case err := <-first:
		t.Fatalf("request finished before simulation started: %v", err)
	case <-ctx.Done():
		t.Fatal("simulation did not start")
	}
	fastBody := strings.Replace(testRunBody, `"paths":2`, `"paths":1`, 1)
	response, err := post(ctx, "", fastBody)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("concurrent request returned %s", response.Status)
	}
	abort()
	select {
	case err := <-first:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("aborted request error: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("client did not abort")
	}
	select {
	case <-finished:
	case <-ctx.Done():
		t.Fatal("client cancellation did not reach simulation")
	}
	response, err = post(ctx, "", fastBody)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/json" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("request after cancellation returned %s", response.Status)
	}
	if err := json.NewDecoder(response.Body).Decode(new(runResult)); err != nil {
		t.Fatalf("invalid successful response: %v", err)
	}
}

func TestServeLoopbackAndShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stdout, writer := io.Pipe()
	defer stdout.Close()
	done := make(chan error, 1)
	go func() {
		err := Serve(ctx, writer)
		writer.CloseWithError(err)
		done <- err
	}()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	address, err := url.Parse(strings.TrimSpace(line))
	if err != nil || address.Scheme != "http" || address.Hostname() != "127.0.0.1" || address.Port() == "" {
		t.Fatalf("invalid loopback URL %q (%v)", line, err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(address.String())
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || !strings.Contains(string(data), "QuantaSpindle") {
		t.Fatalf("failed to load embedded page: %s (%v)", response.Status, err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}
