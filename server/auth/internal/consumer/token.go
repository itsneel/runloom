package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ErrInvalidClient represents a rejected client-credentials exchange.
var ErrInvalidClient = errors.New("invalid client credentials")

var errTokenUnavailable = errors.New("identity provider unavailable")

// Token is the complete public response. Never relay other Keycloak fields.
type Token struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

// Exchange sends only the service account credentials to the configured token endpoint.
func Exchange(ctx context.Context, endpoint, id, secret string) (Token, error) {
	result, err := requestToken(ctx, keycloakClient(), endpoint, id, secret)
	if err != nil {
		return Token{}, err
	}
	if !strings.EqualFold(result.TokenType, "Bearer") || result.ExpiresIn <= 0 {
		return Token{}, errTokenUnavailable
	}
	result.TokenType = "Bearer"
	return result, nil
}

func requestToken(
	ctx context.Context, client *http.Client, endpoint, id, secret string,
) (Token, error) {
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {id},
		"client_secret": {secret},
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, errTokenUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return Token{}, errTokenUnavailable
	}
	var result Token
	if resp.StatusCode == http.StatusOK {
		err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result)
	}
	if closeErr := resp.Body.Close(); closeErr != nil || err != nil {
		return Token{}, errTokenUnavailable
	}
	switch resp.StatusCode {
	case 400, 401, 403:
		return Token{}, ErrInvalidClient
	case 200:
		if result.AccessToken != "" {
			return result, nil
		}
	}
	return Token{}, errTokenUnavailable
}
