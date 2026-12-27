package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const (
	publicIPTimeout          = 10 * time.Second
	maxPublicIPResponseBytes = 4096
)

func lookupPublicIPv4(ctx context.Context, source string) (netip.Addr, error) {
	return lookupPublicIPv4WithTransport(ctx, source, http.DefaultTransport)
}

func lookupPublicIPv4WithTransport(ctx context.Context, source string, transport http.RoundTripper) (netip.Addr, error) {
	var endpoint string
	var parseResponse func([]byte) (string, error)
	switch source {
	case porkbunSource:
		endpoint, parseResponse = "https://api-ipv4.porkbun.com/api/json/v3/ip", parsePorkbunIPResponse
	case ipifySource:
		endpoint, parseResponse = "https://api.ipify.org", parsePlainIPResponse
	default:
		return netip.Addr{}, errors.New("unknown public IP source; use porkbun or ipify")
	}

	body, err := fetchPublicIPResponse(ctx, endpoint, transport)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%s IP lookup: %w", source, err)
	}

	address, err := parseResponse(body)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%s IP lookup: %w", source, err)
	}

	ip, err := netip.ParseAddr(address)
	if err != nil || !ip.Is4() {
		return netip.Addr{}, fmt.Errorf("%s IP lookup: expected a valid IPv4 address", source)
	}
	return ip, nil
}

func fetchPublicIPResponse(ctx context.Context, endpoint string, transport http.RoundTripper) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	client := http.Client{
		Transport: transport,
		Timeout:   publicIPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return nil, context.DeadlineExceeded
		case errors.Is(err, context.Canceled):
			return nil, context.Canceled
		default:
			return nil, errors.New("request failed")
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPublicIPResponseBytes+1))
	if err != nil {
		return nil, errors.New("could not read response")
	}
	if len(body) > maxPublicIPResponseBytes {
		return nil, errors.New("response is too large")
	}
	return body, nil
}

func parsePlainIPResponse(body []byte) (string, error) {
	return strings.TrimSpace(string(body)), nil
}

func parsePorkbunIPResponse(body []byte) (string, error) {
	var response struct {
		Status string `json:"status"`
		YourIP string `json:"yourIp"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", errors.New("invalid JSON response")
	}
	if response.Status != "SUCCESS" {
		return "", errors.New("response did not report success")
	}
	return response.YourIP, nil
}
