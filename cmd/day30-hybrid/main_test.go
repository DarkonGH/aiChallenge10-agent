package main

import "testing"

func TestCloudEndpointAddr(t *testing.T) {
	cases := []struct {
		base string
		want string
		ok   bool
	}{
		{"https://opencode.ai/inference/openai/v1", "opencode.ai:443", true},
		{"http://127.0.0.1:11434/v1", "127.0.0.1:11434", true},
		{"http://localhost", "localhost:80", true},
		{"", "", false},
		{"opencode.ai/inference", "", false},
	}
	for _, c := range cases {
		got, ok := cloudEndpointAddr(c.base)
		if got != c.want || ok != c.ok {
			t.Errorf("cloudEndpointAddr(%q) = %q, %v; want %q, %v", c.base, got, ok, c.want, c.ok)
		}
	}
}

func TestProxyHealthURL(t *testing.T) {
	cases := []struct {
		base string
		want string
		ok   bool
	}{
		{"http://127.0.0.1:8090/v1", "http://127.0.0.1:8090/healthz/upstream", true},
		{"http://localhost:8090", "http://localhost:8090/healthz/upstream", true},
		{"https://opencode.ai/inference/openai/v1", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := proxyHealthURL(c.base)
		if got != c.want || ok != c.ok {
			t.Errorf("proxyHealthURL(%q) = %q, %v; want %q, %v", c.base, got, ok, c.want, c.ok)
		}
	}
}

func TestIsNetworkCloudError(t *testing.T) {
	network := []string{
		`dial tcp: lookup opencode.ai: no such host`,
		`Post "https://example": dial tcp 127.0.0.1:1: connect: connection refused`,
		`network is unreachable`,
		`i/o timeout`,
		`status 502: proxy: upstream unavailable`,
	}
	for _, msg := range network {
		if !isNetworkCloudError(msg) {
			t.Errorf("isNetworkCloudError(%q) = false, want true", msg)
		}
	}
	provider := []string{
		`status 401: invalid api key`,
		`status 404: model not found`,
		`status 500: internal error`,
	}
	for _, msg := range provider {
		if isNetworkCloudError(msg) {
			t.Errorf("isNetworkCloudError(%q) = true, want false", msg)
		}
	}
}
