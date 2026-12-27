package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testServiceAccount = `{
	"type": "service_account",
	"project_id": %q,
	"client_email": "ddns@key-project.iam.gserviceaccount.com",
	"private_key": "test-key-material",
	"token_uri": "https://not-google.example/token",
	"audience": "https://not-google.example/token"
}`

func TestLoadCloudDNSCredentials(t *testing.T) {
	tests := []struct {
		name            string
		keyProject      string
		projectOverride string
		wantProject     string
	}{
		{"project from key", "key-project", "", "key-project"},
		{"override targets a different project", "key-project", "dns-project", "dns-project"},
		{"override supplies a missing project", "", "dns-project", "dns-project"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeTestServiceAccount(t, fmt.Sprintf(testServiceAccount, tt.keyProject))
			credentials, err := loadCloudDNSCredentials(path, tt.projectOverride)
			if err != nil {
				t.Fatal(err)
			}
			if credentials.project != tt.wantProject {
				t.Errorf("got project %q, want %q", credentials.project, tt.wantProject)
			}
			config := credentials.oauthConfig
			if config.Email != "ddns@key-project.iam.gserviceaccount.com" {
				t.Error("did not use the service account from the key")
			}
			if config.TokenURL != "https://oauth2.googleapis.com/token" || config.Audience != config.TokenURL {
				t.Error("did not use Google's OAuth endpoint for the token URL and audience")
			}
			if !slices.Equal(config.Scopes, []string{"https://www.googleapis.com/auth/ndev.clouddns.readwrite"}) {
				t.Errorf("got scopes %v, want only the Cloud DNS read/write scope", config.Scopes)
			}
		})
	}
}

func TestLoadCloudDNSCredentialsRejectsInvalidKey(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantError string
	}{
		{"invalid JSON", `{"private_key":"test-key-material"`, "invalid JSON"},
		{"wrong credential type", `{"type":"authorized_user","private_key":"test-key-material"}`, "expected a Google service-account JSON key"},
		{"missing private key", `{"type":"service_account","client_email":"ddns@example.com"}`, "must contain client_email and private_key"},
		{"missing project", fmt.Sprintf(testServiceAccount, ""), "pass --project"},
		{"invalid project", fmt.Sprintf(testServiceAccount, "../other"), "invalid project ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := loadCloudDNSCredentials(writeTestServiceAccount(t, tt.body), "")
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("got %v, want error containing %q", err, tt.wantError)
			}
			if strings.Contains(err.Error(), "test-key-material") {
				t.Error("error included private key material")
			}
		})
	}
}

func TestLoadCloudDNSCredentialsMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gcloud.json")
	_, err := loadCloudDNSCredentials(path, "dns-project")
	if err == nil || !strings.Contains(err.Error(), "check the read-only mount and container user") {
		t.Errorf("got %v, want guidance for an unreadable key file", err)
	}
}

func writeTestServiceAccount(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gcloud.json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
