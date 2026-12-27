package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func TestRunReportsUsage(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run(context.Background(), []string{"--help"}, &out, &errOut)
		if code != 0 || !strings.Contains(out.String(), "Usage: gcloud-ddns") || errOut.Len() != 0 {
			t.Errorf("exit %d, stdout %q, stderr %q; want help on stdout", code, &out, &errOut)
		}
	})
	t.Run("invalid arguments", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run(context.Background(), []string{"example.com", "home"}, &out, &errOut)
		if code == 0 || out.Len() != 0 || !strings.Contains(errOut.String(), "Error: --zone is required\nUsage: gcloud-ddns") {
			t.Errorf("exit %d, stdout %q, stderr %q; want usage error on stderr", code, &out, &errOut)
		}
	})
}

func TestUpdateARecordSet(t *testing.T) {
	const nextIP = "203.0.113.8"
	const changedRecordJSON = `{"name":"home.example.com.","type":"A","ttl":0,"rrdatas":["203.0.113.8"]}`
	tests := []struct {
		name           string
		publicIP       string
		dryRun         bool
		changeStatus   int
		changeResponse string
		changeError    error
		wantWrites     int
		wantOutput     string
		wantError      string
	}{
		{
			name: "unchanged", publicIP: "198.51.100.4",
			wantOutput: "Unchanged: home.example.com A 198.51.100.4\n",
		},
		{
			name: "dry run", publicIP: nextIP, dryRun: true,
			wantOutput: "Dry run: would update home.example.com A 198.51.100.4 -> 203.0.113.8\n",
		},
		{
			name: "pending change accepted", publicIP: nextIP,
			changeStatus: http.StatusOK, changeResponse: `{"id":"7","status":"pending"}`, wantWrites: 1,
			wantOutput: "Updated: home.example.com A 198.51.100.4 -> 203.0.113.8\n",
		},
		{
			name: "stale record set", publicIP: nextIP,
			changeStatus: http.StatusPreconditionFailed, changeResponse: "private-response-text", wantWrites: 1,
			wantError: "record set changed since it was read",
		},
		{
			name: "malformed success response", publicIP: nextIP,
			changeStatus: http.StatusOK, changeResponse: "private-response-text", wantWrites: 1,
			wantError: "outcome unknown; check the current record",
		},
		{
			name: "lost change response", publicIP: nextIP,
			changeError: errors.New("private-response-text"), wantWrites: 1,
			wantError: "outcome unknown; check the current record",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newCloudDNSClient("dns-project", "example-zone", "fake-token")
			reads, writes := 0, 0
			client.httpClient.Transport = testRoundTripper(func(req *http.Request) (*http.Response, error) {
				switch req.Method {
				case http.MethodGet:
					reads++
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(testRecordJSON))}, nil
				case http.MethodPost:
					writes++
					if reads != 1 || tt.wantWrites == 0 {
						t.Fatal("unexpected DNS write")
					}
					assertRecordSetChange(t, req, testRecordJSON, changedRecordJSON)
					if tt.changeError != nil {
						return nil, tt.changeError
					}
					return &http.Response{StatusCode: tt.changeStatus, Body: io.NopCloser(strings.NewReader(tt.changeResponse))}, nil
				default:
					t.Fatalf("unexpected HTTP method %s", req.Method)
					return nil, nil
				}
			})

			var out bytes.Buffer
			opts := options{recordOwner: testRecordOwner, dryRun: tt.dryRun}
			err := updateARecordSet(context.Background(), client, opts, netip.MustParseAddr(tt.publicIP), &out)
			if tt.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("got %v, want an error containing %q", err, tt.wantError)
			} else if strings.Contains(err.Error(), "private-response-text") {
				t.Error("error included the response body")
			}
			if out.String() != tt.wantOutput {
				t.Errorf("got output %q, want %q", &out, tt.wantOutput)
			}
			if reads != 1 || writes != tt.wantWrites {
				t.Errorf("made %d reads and %d writes, want 1 read and %d writes", reads, writes, tt.wantWrites)
			}
		})
	}
}

func TestUpdateARecordSetDoesNotWriteWhenReadFails(t *testing.T) {
	client := newCloudDNSClient("dns-project", "example-zone", "fake-token")
	client.httpClient.Transport = testRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatalf("unexpected %s after a failed record read", req.Method)
		}
		return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
	})

	var out bytes.Buffer
	opts := options{recordOwner: testRecordOwner}
	err := updateARecordSet(context.Background(), client, opts, netip.MustParseAddr("203.0.113.8"), &out)
	if err == nil || !strings.Contains(err.Error(), "A record not found") {
		t.Errorf("got %v, want a missing record error", err)
	}
	if out.Len() != 0 {
		t.Errorf("got output %q, want none", &out)
	}
}

func assertRecordSetChange(t *testing.T, req *http.Request, wantDeletion, wantAddition string) {
	t.Helper()
	const wantURL = "https://dns.googleapis.com/dns/v1/projects/dns-project/managedZones/example-zone/changes"
	if req.URL.String() != wantURL {
		t.Errorf("got %s, want %s", req.URL, wantURL)
	}
	if req.Header.Get("Authorization") != "Bearer fake-token" || req.Header.Get("Content-Type") != "application/json" {
		t.Error("write did not send the expected authorization and JSON headers")
	}
	var change struct {
		Deletions []map[string]any `json:"deletions"`
		Additions []map[string]any `json:"additions"`
	}
	if err := json.NewDecoder(req.Body).Decode(&change); err != nil {
		t.Fatal(err)
	}
	if len(change.Deletions) != 1 || len(change.Additions) != 1 {
		t.Fatalf("got %d deletions and %d additions, want one each", len(change.Deletions), len(change.Additions))
	}
	assertRecordSetJSON(t, change.Deletions[0], wantDeletion)
	assertRecordSetJSON(t, change.Additions[0], wantAddition)
}

func assertRecordSetJSON(t *testing.T, got map[string]any, wantJSON string) {
	t.Helper()
	var want map[string]any
	if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got record set %v, want %v", got, want)
	}
}
