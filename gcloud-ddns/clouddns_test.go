package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
)

const (
	testRecordOwner = "home.example.com."
	testRecordJSON  = `{
	"kind":"dns#resourceRecordSet",
	"name":"home.example.com.",
	"type":"A",
	"ttl":0,
	"rrdatas":["198.51.100.4"],
	"signatureRrdatas":["signature-placeholder"]
}`
)

func TestReadCloudDNSARecordSet(t *testing.T) {
	client := newCloudDNSClient("dns-project", "example-zone", "fake-token")
	client.httpClient.Transport = testRoundTripper(func(req *http.Request) (*http.Response, error) {
		const wantURL = "https://dns.googleapis.com/dns/v1/projects/dns-project/managedZones/example-zone/rrsets/home.example.com./A"
		if req.Method != http.MethodGet || req.URL.String() != wantURL || req.Body != nil {
			t.Errorf("expected a GET without a body to %s, got %s %s", wantURL, req.Method, req.URL)
		}
		if req.Header.Get("Authorization") != "Bearer fake-token" {
			t.Error("request did not include the access token")
		}
		if _, ok := req.Context().Deadline(); !ok {
			t.Error("request has no deadline")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(testRecordJSON))}, nil
	})

	record, err := client.readARecordSet(context.Background(), testRecordOwner)
	if err != nil {
		t.Fatal(err)
	}
	if record.name != testRecordOwner || record.ttl != 0 || record.address.String() != "198.51.100.4" {
		t.Errorf("got %s A %s with TTL %d, want %s A 198.51.100.4 with TTL 0", record.name, record.address, record.ttl, testRecordOwner)
	}
	if string(record.rawJSON) != testRecordJSON {
		t.Error("did not preserve the original record set")
	}
}

func TestReadCloudDNSARecordSetRejectsResponse(t *testing.T) {
	const privateResponse = "private-response-text"
	tests := []struct {
		name      string
		status    int
		body      string
		wantError string
	}{
		{"missing record", http.StatusNotFound, privateResponse, "A record not found"},
		{"rejected access", http.StatusForbidden, privateResponse, "HTTP 403"},
		{"redirect", http.StatusTemporaryRedirect, "", "HTTP 307"},
		{"oversized body", http.StatusOK, testRecordJSON + strings.Repeat(" ", maxCloudDNSResponseBytes), "response is too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newCloudDNSClient("dns-project", "example-zone", "fake-token")
			requests := 0
			client.httpClient.Transport = testRoundTripper(func(*http.Request) (*http.Response, error) {
				requests++
				return &http.Response{
					StatusCode: tt.status,
					Header:     http.Header{"Location": {"https://redirect.example/"}},
					Body:       io.NopCloser(strings.NewReader(tt.body)),
				}, nil
			})

			_, err := client.readARecordSet(context.Background(), testRecordOwner)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("got %v, want error containing %q", err, tt.wantError)
			} else if strings.Contains(err.Error(), privateResponse) || strings.Contains(err.Error(), "fake-token") {
				t.Error("error included raw response text or the access token")
			}
			if requests != 1 {
				t.Errorf("made %d requests, want 1", requests)
			}
		})
	}
}

func TestReadCloudDNSARecordSetHidesTransportError(t *testing.T) {
	client := newCloudDNSClient("dns-project", "example-zone", "fake-token")
	client.httpClient.Transport = testRoundTripper(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("private transport error containing fake-token")
	})
	_, err := client.readARecordSet(context.Background(), testRecordOwner)
	if err == nil || err.Error() != "Cloud DNS read: request failed" {
		t.Errorf("got %v, want a sanitized request error", err)
	}
}

func TestReadCloudDNSARecordSetPreservesBodyDeadline(t *testing.T) {
	client := newCloudDNSClient("dns-project", "example-zone", "fake-token")
	client.httpClient.Transport = testRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(iotest.ErrReader(context.DeadlineExceeded))}, nil
	})
	if _, err := client.readARecordSet(context.Background(), testRecordOwner); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want deadline error", err)
	}
}

func TestParseCloudDNSARecordSetRejectsUnsafeRecord(t *testing.T) {
	tests := []struct {
		name      string
		field     string
		value     any
		wantError string
	}{
		{"wrong owner", "name", "other.example.com.", "name or type did not match"},
		{"wrong type", "type", "AAAA", "name or type did not match"},
		{"routing policy", "routingPolicy", json.RawMessage(`{"wrr":{"items":[]}}`), "routing policy"},
		{"no addresses", "rrdatas", []string{}, "exactly one address"},
		{"multiple addresses", "rrdatas", []string{"198.51.100.4", "198.51.100.5"}, "exactly one address"},
		{"IPv6 address", "rrdatas", []string{"2001:db8::1"}, "valid IPv4 address"},
		{"missing TTL", "ttl", nil, "invalid TTL"},
		{"negative TTL", "ttl", -1, "invalid TTL"},
		{"non-integer TTL", "ttl", 1.5, "invalid record set JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response := map[string]any{
				"name":    testRecordOwner,
				"type":    "A",
				"ttl":     600,
				"rrdatas": []string{"198.51.100.4"},
			}
			if tt.value == nil {
				delete(response, tt.field)
			} else {
				response[tt.field] = tt.value
			}
			body, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parseCloudDNSARecordSet(testRecordOwner, body); err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("got %v, want error containing %q", err, tt.wantError)
			}
		})
	}
}

func TestParseCloudDNSARecordSetRejectsAmbiguousJSON(t *testing.T) {
	base := strings.TrimSuffix(testRecordJSON, "}")
	tests := []struct {
		name string
		body string
	}{
		{"duplicate routing policy", base + `,"routingPolicy":{},"routingPolicy":null}`},
		{"wrong case on routing policy", base + `,"RoutingPolicy":{}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseCloudDNSARecordSet(testRecordOwner, []byte(tt.body)); err == nil || !strings.Contains(err.Error(), "invalid record set JSON") {
				t.Errorf("got %v, want an invalid JSON error", err)
			}
		})
	}
}
