package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"
)

const tokenExchangeTimeout = 10 * time.Second

func (credentials cloudDNSCredentials) accessToken(ctx context.Context) (string, error) {
	return credentials.accessTokenWithTransport(ctx, http.DefaultTransport)
}

func (credentials cloudDNSCredentials) accessTokenWithTransport(ctx context.Context, transport http.RoundTripper) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, tokenExchangeTimeout)
	defer cancel()
	client := &http.Client{
		Transport: tokenContextTransport{ctx: ctx, base: transport},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, client)

	token, err := credentials.oauthConfig.TokenSource(ctx).Token()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("Google token exchange: %w", ctx.Err())
		}
		var rejected *oauth2.RetrieveError
		if errors.As(err, &rejected) {
			return "", fmt.Errorf("Google token exchange: HTTP %d", rejected.Response.StatusCode)
		}
		return "", errors.New("Google token exchange failed; check the service-account key and connectivity")
	}
	if token.AccessToken == "" {
		return "", errors.New("Google token exchange returned no access token")
	}
	return token.AccessToken, nil
}

type tokenContextTransport struct {
	ctx  context.Context
	base http.RoundTripper
}

func (transport tokenContextTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport.base.RoundTrip(req.WithContext(transport.ctx))
}
