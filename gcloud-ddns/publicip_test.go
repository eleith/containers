package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLookupPublicIPv4(t *testing.T) {
	tests := []struct {
		source string
		url    string
		body   string
	}{
		{
			source: "porkbun",
			url:    "https://api-ipv4.porkbun.com/api/json/v3/ip",
			body:   `{"status":"SUCCESS","yourIp":"198.51.100.4"}`,
		},
		{
			source: "ipify",
			url:    "https://api.ipify.org",
			body:   "198.51.100.4\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			transport := publicIPRoundTripper(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.String() != tt.url {
					t.Errorf("got %s %s, want GET %s", req.Method, req.URL, tt.url)
				}
				if req.Header.Get("Authorization") != "" || req.URL.User != nil {
					t.Error("IP lookup sent credentials")
				}
				if req.Body != nil {
					t.Error("IP lookup sent a request body")
				}
				if _, ok := req.Context().Deadline(); !ok {
					t.Error("IP lookup has no deadline")
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tt.body))}, nil
			})

			ip, err := lookupPublicIPv4WithTransport(context.Background(), tt.source, transport)
			if err != nil {
				t.Fatal(err)
			}
			if got := ip.String(); got != "198.51.100.4" {
				t.Errorf("got %s, want 198.51.100.4", got)
			}
		})
	}
}

func TestLookupPublicIPv4RejectsInvalidResponse(t *testing.T) {
	const privateResponse = "private-response-text"
	tests := []struct {
		name      string
		source    string
		body      string
		status    int
		wantError string
	}{
		{"HTTP error", "porkbun", privateResponse, http.StatusServiceUnavailable, "HTTP 503"},
		{"redirect", "ipify", "", http.StatusFound, "HTTP 302"},
		{"invalid JSON", "porkbun", privateResponse, http.StatusOK, "invalid JSON response"},
		{"provider error", "porkbun", `{"status":"ERROR","yourIp":"198.51.100.4"}`, http.StatusOK, "did not report success"},
		{"missing address", "porkbun", `{"status":"SUCCESS"}`, http.StatusOK, "expected a valid IPv4 address"},
		{"IPv6", "ipify", "2001:db8::1", http.StatusOK, "expected a valid IPv4 address"},
		{"mapped IPv6", "ipify", "::ffff:198.51.100.4", http.StatusOK, "expected a valid IPv4 address"},
		{"extra text", "ipify", "198.51.100.4\n198.51.100.5", http.StatusOK, "expected a valid IPv4 address"},
		{"oversized body", "ipify", strings.Repeat(" ", maxPublicIPResponseBytes) + "198.51.100.4", http.StatusOK, "response is too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := strings.NewReader(tt.body)
			requests := 0
			transport := publicIPRoundTripper(func(*http.Request) (*http.Response, error) {
				requests++
				return &http.Response{
					StatusCode: tt.status,
					Header:     http.Header{"Location": {"https://redirect.example/"}},
					Body:       io.NopCloser(body),
				}, nil
			})

			_, err := lookupPublicIPv4WithTransport(context.Background(), tt.source, transport)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("got %v, want error containing %q", err, tt.wantError)
			} else if strings.Contains(err.Error(), privateResponse) {
				t.Error("error included raw response text")
			}
			if requests != 1 {
				t.Errorf("made %d requests, want 1", requests)
			}
			if got := len(tt.body) - body.Len(); got > maxPublicIPResponseBytes+1 {
				t.Errorf("read %d bytes, want at most %d", got, maxPublicIPResponseBytes+1)
			}
		})
	}
}

func TestLookupPublicIPv4Deadline(t *testing.T) {
	transport := publicIPRoundTripper(func(*http.Request) (*http.Response, error) {
		return nil, context.DeadlineExceeded
	})
	if _, err := lookupPublicIPv4WithTransport(context.Background(), "porkbun", transport); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want deadline error", err)
	}
}

func TestLookupPublicIPv4RejectsUnknownSource(t *testing.T) {
	transport := publicIPRoundTripper(func(*http.Request) (*http.Response, error) {
		t.Fatal("made an HTTP request for an unknown IP source")
		return nil, nil
	})
	if _, err := lookupPublicIPv4WithTransport(context.Background(), "unknown", transport); err == nil {
		t.Error("accepted an unknown IP source")
	}
}

type publicIPRoundTripper func(*http.Request) (*http.Response, error)

func (f publicIPRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
