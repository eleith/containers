package main

import (
	"bytes"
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
	path := "/rrsets/" + url.PathEscape(recordOwner) + "/A"
	req, err := client.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return aRecordSet{}, fmt.Errorf("Cloud DNS read: %w", err)
	}

	resp, err := client.httpClient.Do(req)
	if err != nil {
		return aRecordSet{}, fmt.Errorf("Cloud DNS read: %w", safeCloudDNSError(err, "request failed"))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return aRecordSet{}, errors.New("Cloud DNS read: A record not found (HTTP 404); check the project, zone, and record name")
	}
	if resp.StatusCode != http.StatusOK {
		return aRecordSet{}, fmt.Errorf("Cloud DNS read: HTTP %d", resp.StatusCode)
	}
	body, err := readCloudDNSResponse(resp.Body)
	if err != nil {
		return aRecordSet{}, fmt.Errorf("Cloud DNS read: %w", err)
	}

	record, err := parseCloudDNSARecordSet(recordOwner, body)
	if err != nil {
		return aRecordSet{}, fmt.Errorf("Cloud DNS read: %w", err)
	}
	return record, nil
}

func (client *cloudDNSClient) replaceARecordSet(ctx context.Context, old aRecordSet, address netip.Addr) error {
	if len(old.rawJSON) == 0 || !address.Is4() {
		return errors.New("Cloud DNS update requires the original record set and a valid replacement IPv4 address")
	}
	type addition struct {
		Name      string   `json:"name"`
		Type      string   `json:"type"`
		TTL       int      `json:"ttl"`
		Addresses []string `json:"rrdatas"`
	}
	change := struct {
		Deletions []jsontext.Value `json:"deletions"`
		Additions []addition       `json:"additions"`
	}{
		Deletions: []jsontext.Value{old.rawJSON},
		Additions: []addition{{Name: old.name, Type: "A", TTL: old.ttl, Addresses: []string{address.String()}}},
	}
	body, err := json.Marshal(change)
	if err != nil {
		return errors.New("Cloud DNS update: could not encode the replacement")
	}
	req, err := client.newRequest(ctx, http.MethodPost, "/changes", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("Cloud DNS update: %w", err)
	}

	resp, err := client.httpClient.Do(req)
	if err != nil {
		return unknownCloudDNSUpdate(safeCloudDNSError(err, "request failed"))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusPreconditionFailed {
		return errors.New("Cloud DNS update: record set changed since it was read (HTTP 412); refusing to overwrite it")
	}
	if resp.StatusCode >= http.StatusInternalServerError {
		return unknownCloudDNSUpdate(fmt.Errorf("HTTP %d", resp.StatusCode))
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("Cloud DNS update: HTTP %d", resp.StatusCode)
	}

	responseBody, err := readCloudDNSResponse(resp.Body)
	if err != nil {
		return unknownCloudDNSUpdate(err)
	}
	if !isAcceptedChangeResponse(responseBody) {
		return unknownCloudDNSUpdate(errors.New("invalid change response"))
	}
	return nil
}

func isAcceptedChangeResponse(body []byte) bool {
	var result struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return false
	}
	return result.ID != "" && (result.Status == "pending" || result.Status == "done")
}

func unknownCloudDNSUpdate(err error) error {
	return fmt.Errorf("Cloud DNS update outcome unknown; check the current record: %w", err)
}

func (client *cloudDNSClient) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, client.zoneURL+path, body)
	if err != nil {
		return nil, errors.New("could not build request")
	}
	req.Header.Set("Authorization", "Bearer "+client.accessToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func readCloudDNSResponse(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxCloudDNSResponseBytes+1))
	if err != nil {
		return nil, safeCloudDNSError(err, "could not read response")
	}
	if len(data) > maxCloudDNSResponseBytes {
		return nil, errors.New("response is too large")
	}
	return data, nil
}

func safeCloudDNSError(err error, fallback string) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return context.Canceled
	default:
		return errors.New(fallback)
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
