package main

import (
	"strings"
	"testing"
)

func TestParseArgs(t *testing.T) {
	label := strings.Repeat("a", 63)
	domain := strings.Join([]string{label, label, label, label[:59]}, ".")
	tests := []struct {
		name string
		args []string
		want options
	}{
		{
			name: "defaults to porkbun without a project override",
			args: []string{"--zone", "example-com-public", "example.com", "home"},
			want: options{zone: "example-com-public", recordOwner: "home.example.com.", ipSource: "porkbun"},
		},
		{
			name: "dry run with IP source and legacy project overrides",
			args: []string{
				"--project", "example.net:other-project", "--zone", "example-zone",
				"--dry-run", "--ip-source", "ipify", "Example.CO.UK", "Services.Home",
			},
			want: options{
				project: "example.net:other-project", zone: "example-zone",
				recordOwner: "services.home.example.co.uk.", ipSource: "ipify", dryRun: true,
			},
		},
		{
			name: "apex with numeric zone ID and explicit porkbun source",
			args: []string{"--zone", "12345", "--ip-source", "porkbun", "example.com", ""},
			want: options{zone: "12345", recordOwner: "example.com.", ipSource: "porkbun"},
		},
		{
			name: "maximum composed hostname length",
			args: []string{"--zone", "example-zone", domain, "a"},
			want: options{zone: "example-zone", recordOwner: "a." + domain + ".", ipSource: "porkbun"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseArgs(tt.args)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseArgsRejectsInvalidInput(t *testing.T) {
	label := strings.Repeat("a", 63)
	longDomain := strings.Join([]string{label, label, label, label[:60]}, ".")
	tests := []struct {
		name      string
		args      []string
		wantError string
	}{
		{"missing zone", []string{"example.com", "home"}, "--zone is required"},
		{"blank zone", []string{"--zone", " ", "example.com", "home"}, "expected a managed zone name or ID"},
		{"empty project override", []string{"--zone", "example-zone", "--project", "", "example.com", "home"}, "expected a project ID"},
		{"unknown IP source", []string{"--zone", "example-zone", "--ip-source", "udp", "example.com", "home"}, "expected porkbun or ipify"},
		{"missing relative name", []string{"--zone", "example-zone", "example.com"}, "expected <domain> <name>"},
		{"flag after positionals", []string{"--zone", "example-zone", "example.com", "home", "--dry-run"}, "put flags before the domain"},
		{"dry run cannot be turned off", []string{"--zone", "example-zone", "--dry-run", "--dry-run=false", "example.com", "home"}, "omit --dry-run to apply the update"},
		{"trailing dot on domain", []string{"--zone", "example-zone", "example.com.", "home"}, "invalid domain"},
		{"trailing dot on relative name", []string{"--zone", "example-zone", "example.com", "home.example.com."}, "invalid record name"},
		{"empty label", []string{"--zone", "example-zone", "example..com", "home"}, "invalid domain"},
		{"non-ASCII label", []string{"--zone", "example-zone", "K.example.com", "home"}, "invalid domain"},
		{"path as relative name", []string{"--zone", "example-zone", "example.com", "../home"}, "invalid record name"},
		{"label too long", []string{"--zone", "example-zone", "example.com", label + "a"}, "invalid record name"},
		{"combined name too long", []string{"--zone", "example-zone", longDomain, "a"}, "full record name is too long"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseArgs(tt.args)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("got %v, want error containing %q", err, tt.wantError)
			}
		})
	}
}

func TestParseArgsDoesNotConsumeDryRunAsAValue(t *testing.T) {
	for _, tt := range []struct{ flag, value string }{
		{"--zone", "next-zone"},
		{"--project", "next-project"},
		{"--ip-source", "porkbun"},
	} {
		t.Run(tt.flag, func(t *testing.T) {
			args := []string{"--zone", "example-zone", tt.flag, "--dry-run", tt.flag, tt.value, "example.com", "home"}
			if _, err := parseArgs(args); err == nil {
				t.Fatalf("accepted %q as the value of %s", "--dry-run", tt.flag)
			}
		})
	}
}
