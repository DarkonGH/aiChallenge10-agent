package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testProxy(upstream, token string) *proxy {
	return &proxy{
		upstream:    upstream,
		apiKey:      "upstream-secret",
		extra:       map[string]string{"x-opencode-session": "goagent-cli"},
		clientToken: token,
		http:        &http.Client{},
	}
}

func TestUpstreamPath(t *testing.T) {
	tests := map[string]string{
		"/v1/chat/completions": "/chat/completions",
		"/v1/models":           "/models",
		"/chat/completions":    "/chat/completions",
		"/healthz":             "/healthz",
	}
	for in, want := range tests {
		if got := upstreamPath(in); got != want {
			t.Errorf("upstreamPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProxyForwardsUpstreamAuthAndHeaders(t *testing.T) {
	var gotPath, gotAuth, gotSession, gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotSession = r.Header.Get("x-opencode-session")
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[]}`)
	}))
	defer upstream.Close()

	p := testProxy(upstream.URL+"/v1", "client-token")
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"m"}`))
	req.Header.Set("Authorization", "Bearer client-token")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if gotPath != "/v1/chat/completions" {
		t.Errorf("upstream path = %q", gotPath)
	}
	if gotAuth != "Bearer upstream-secret" {
		t.Errorf("upstream auth = %q, cloud key was not substituted", gotAuth)
	}
	if gotSession != "goagent-cli" {
		t.Errorf("upstream extra header = %q", gotSession)
	}
	if gotBody != `{"model":"m"}` {
		t.Errorf("upstream body = %q", gotBody)
	}
}

func TestProxyRequiresClientToken(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()
	p := testProxy(upstream.URL, "client-token")

	for _, tc := range []struct {
		name   string
		header string
		want   int
	}{
		{"missing", "", http.StatusUnauthorized},
		{"wrong", "Bearer nope", http.StatusUnauthorized},
		{"correct", "Bearer client-token", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			p.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestProxyHealthDoesNotNeedToken(t *testing.T) {
	p := testProxy("http://127.0.0.1:1", "client-token")
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("health = %d %s", rec.Code, rec.Body.String())
	}
}

func TestProxyUpstreamHealth(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer upstream.Close()

	ok := testProxy(upstream.URL, "client-token")
	req := httptest.NewRequest(http.MethodGet, "/healthz/upstream", nil)
	rec := httptest.NewRecorder()
	ok.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upstream health = %d %s", rec.Code, rec.Body.String())
	}

	down := testProxy("http://127.0.0.1:1", "client-token")
	req = httptest.NewRequest(http.MethodGet, "/healthz/upstream", nil)
	rec = httptest.NewRecorder()
	down.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("downstream health = %d, want 502", rec.Code)
	}
}

func TestProxyStreamsBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer upstream.Close()

	p := testProxy(upstream.URL, "")
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Body.String(); !strings.Contains(got, "data: one") || !strings.Contains(got, "[DONE]") {
		t.Fatalf("stream body = %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestProxyUpstreamFailure(t *testing.T) {
	p := testProxy("http://127.0.0.1:1", "")
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
}
