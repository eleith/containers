package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

const (
	cloudDNSBaseURL          = "https://dns.googleapis.com/dns/v1"
	cloudDNSRequestTimeout   = 10 * time.Second
	maxCloudDNSResponseBytes = 64 << 10
)

type cloudDNSClient struct {
	httpClient  http.Client
	zoneURL     string
	accessToken string
}

type aRecordSet struct {
	name    string
	ttl     int
	address netip.Addr
	rawJSON jsontext.Value
}

func newCloudDNSClient(project, zone, accessToken string) *cloudDNSClient {
	return &cloudDNSClient{
		httpClient: http.Client{
			Timeout: cloudDNSRequestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		zoneURL:     cloudDNSBaseURL + "/projects/" + url.PathEscape(project) + "/managedZones/" + url.PathEscape(zone),
		accessToken: accessToken,
	}
}

func (client *cloudDNSClient) readARecordSet(ctx context.Context, recordOwner string) (aRecordSet, error) {
	endpoint := client.zoneURL + "/rrsets/" + url.PathEscape(recordOwner) + "/A"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return aRecordSet{}, errors.New("Cloud DNS read: could not build request")
	}
	req.Header.Set("Authorization", "Bearer "+client.accessToken)

	resp, err := client.httpClient.Do(req)
	if err != nil {
		return aRecordSet{}, cloudDNSReadError(err, "request failed")
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return aRecordSet{}, errors.New("Cloud DNS read: A record not found (HTTP 404); check the project, zone, and record name")
	}
	if resp.StatusCode != http.StatusOK {
		return aRecordSet{}, fmt.Errorf("Cloud DNS read: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCloudDNSResponseBytes+1))
	if err != nil {
		return aRecordSet{}, cloudDNSReadError(err, "could not read response")
	}
	if len(body) > maxCloudDNSResponseBytes {
		return aRecordSet{}, errors.New("Cloud DNS read: response is too large")
	}

	record, err := parseCloudDNSARecordSet(recordOwner, body)
	if err != nil {
		return aRecordSet{}, fmt.Errorf("Cloud DNS read: %w", err)
	}
	return record, nil
}

func cloudDNSReadError(err error, fallback string) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("Cloud DNS read: %w", context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("Cloud DNS read: %w", context.Canceled)
	default:
		return fmt.Errorf("Cloud DNS read: %s", fallback)
	}
}

func parseCloudDNSARecordSet(recordOwner string, body []byte) (aRecordSet, error) {
	var response struct {
		Name          string          `json:"name"`
		Type          string          `json:"type"`
		TTL           *int            `json:"ttl"`
		Addresses     []string        `json:"rrdatas"`
		Signatures    []string        `json:"signatureRrdatas"`
		RoutingPolicy *jsontext.Value `json:"routingPolicy"`
		Kind          string          `json:"kind"`
	}
	if err := json.Unmarshal(body, &response, json.RejectUnknownMembers(true)); err != nil {
		return aRecordSet{}, errors.New("invalid record set JSON")
	}
	if response.Name != recordOwner || response.Type != "A" {
		return aRecordSet{}, errors.New("record set name or type did not match the requested A record")
	}
	if response.RoutingPolicy != nil {
		return aRecordSet{}, errors.New("A record set uses a routing policy; only static records are supported")
	}
	if len(response.Addresses) != 1 {
		return aRecordSet{}, errors.New("expected an A record set with exactly one address")
	}
	if response.TTL == nil || *response.TTL < 0 {
		return aRecordSet{}, errors.New("record set has an invalid TTL")
	}
	address, err := netip.ParseAddr(response.Addresses[0])
	if err != nil || !address.Is4() {
		return aRecordSet{}, errors.New("A record does not contain a valid IPv4 address")
	}
	return aRecordSet{name: response.Name, ttl: *response.TTL, address: address, rawJSON: body}, nil
}
