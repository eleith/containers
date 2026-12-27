package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAccessToken(t *testing.T) {
	credentials := credentialsForTokenTest(t)
	const privateResponse = "private-token-response"
	tests := []struct {
		name      string
		status    int
		body      string
		wantError string
	}{
		{"success", http.StatusOK, `{"access_token":"fake-token","token_type":"Bearer","expires_in":3600}`, ""},
		{"rejected key", http.StatusUnauthorized, privateResponse, "HTTP 401"},
		{"redirect refused", http.StatusTemporaryRedirect, "", "HTTP 307"},
		{"missing token", http.StatusOK, `{"token_type":"Bearer"}`, "returned no access token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			transport := testRoundTripper(func(req *http.Request) (*http.Response, error) {
				requests++
				if req.Method != http.MethodPost || req.URL.String() != "https://oauth2.googleapis.com/token" {
					t.Fatalf("got %s %s, want POST to Google's OAuth endpoint", req.Method, req.URL)
				}
				if _, ok := req.Context().Deadline(); !ok {
					t.Error("token request has no deadline")
				}
				if err := req.ParseForm(); err != nil {
					t.Fatal("could not read token request form")
				}
				if req.PostForm.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || req.PostForm.Get("assertion") == "" {
					t.Error("token request did not contain a JWT assertion")
				}
				headers := make(http.Header)
				if tt.status == http.StatusTemporaryRedirect {
					headers.Set("Location", "https://not-google.example/token")
				}
				return &http.Response{
					StatusCode: tt.status,
					Header:     headers,
					Body:       io.NopCloser(strings.NewReader(tt.body)),
				}, nil
			})

			token, err := credentials.accessTokenWithTransport(context.Background(), transport)
			if requests != 1 {
				t.Errorf("made %d requests, want 1", requests)
			}
			if tt.wantError == "" {
				if err != nil || token != "fake-token" {
					t.Error("did not return the expected access token")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("expected an error containing %q", tt.wantError)
			} else if strings.Contains(err.Error(), privateResponse) {
				t.Error("error included raw response text")
			}
			if token != "" {
				t.Error("returned an access token despite a failed exchange")
			}
		})
	}
}

func credentialsForTokenTest(t *testing.T) cloudDNSCredentials {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	data, err := json.Marshal(map[string]string{
		"type":         "service_account",
		"project_id":   "test-project",
		"client_email": "ddns@test-project.iam.gserviceaccount.com",
		"private_key":  string(keyPEM),
	})
	if err != nil {
		t.Fatal(err)
	}
	path := writeTestServiceAccount(t, string(data))
	credentials, err := loadCloudDNSCredentials(path, "")
	if err != nil {
		t.Fatal(err)
	}
	return credentials
}
