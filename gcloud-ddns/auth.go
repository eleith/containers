package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/oauth2/google"
	"golang.org/x/oauth2/jwt"
)

const (
	serviceAccountKeyPath  = "/run/secrets/gcloud.json"
	cloudDNSReadWriteScope = "https://www.googleapis.com/auth/ndev.clouddns.readwrite"
)

type cloudDNSCredentials struct {
	project     string
	oauthConfig *jwt.Config
}

func loadCloudDNSCredentials(path, projectOverride string) (cloudDNSCredentials, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return cloudDNSCredentials{}, fmt.Errorf("cannot read service-account key %s; check the read-only mount and container user", path)
	}

	var key struct {
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(data, &key); err != nil {
		return cloudDNSCredentials{}, fmt.Errorf("invalid JSON in service-account key %s", path)
	}

	config, err := google.JWTConfigFromJSON(data, cloudDNSReadWriteScope)
	if err != nil {
		return cloudDNSCredentials{}, fmt.Errorf("expected a Google service-account JSON key at %s", path)
	}
	if strings.TrimSpace(config.Email) == "" || len(config.PrivateKey) == 0 {
		return cloudDNSCredentials{}, errors.New("service-account key must contain client_email and private_key")
	}
	config.TokenURL = google.JWTTokenURL
	config.Audience = google.JWTTokenURL

	project := projectOverride
	if project == "" {
		project = key.ProjectID
	}
	if project == "" {
		return cloudDNSCredentials{}, errors.New("service-account key has no project_id; pass --project")
	}
	if !cloudIdentifierPattern.MatchString(project) {
		return cloudDNSCredentials{}, errors.New("invalid project ID; pass --project with the Cloud DNS project ID")
	}
	return cloudDNSCredentials{project: project, oauthConfig: config}, nil
}
