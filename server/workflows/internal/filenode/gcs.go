package filenode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"golang.org/x/oauth2/google"
	"golang.org/x/oauth2/jwt"
)

const (
	googleTokenURL   = "https://oauth2.googleapis.com/token"
	googleStorageURL = "https://storage.googleapis.com"
)

func googleStorage(
	ctx context.Context,
	c Connection,
	secret, key string,
	op Operation,
	limit int64,
) (Result, error) {
	scope := "https://www.googleapis.com/auth/devstorage.read_only"
	if op.Action == "write" || op.Action == "delete" {
		scope = "https://www.googleapis.com/auth/devstorage.read_write"
	}
	client, err := googleClient(ctx, c, secret, scope)
	if err != nil {
		return Result{}, err
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	objects := "/storage/v1/b/" + url.PathEscape(c.Container) + "/o"
	request := func(method, endpoint string, body io.Reader) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, googleStorageURL+endpoint, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept-Encoding", "identity")
		if body != nil {
			req.Header.Set("Content-Type", "application/octet-stream")
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			return nil, fmt.Errorf("Google Cloud Storage returned HTTP %d", resp.StatusCode)
		}
		return resp, nil
	}

	result := Result{Path: op.Path}
	switch op.Action {
	case "read", "write":
		open := func(name string) (io.ReadCloser, error) {
			resp, err := request(
				http.MethodGet,
				objects+"/"+url.PathEscape(path.Join(c.Prefix, name))+"?alt=media",
				nil,
			)
			if err != nil {
				return nil, err
			}
			if resp.ContentLength > limit {
				resp.Body.Close()
				return nil, ErrFileSize
			}
			return resp.Body, nil
		}
		put := func(body io.ReadSeeker) error {
			params := url.Values{"uploadType": {"media"}, "name": {key}}
			resp, err := request(http.MethodPost, "/upload"+objects+"?"+params.Encode(), body)
			if err != nil {
				return err
			}
			return resp.Body.Close()
		}
		return transfer(ctx, op, limit, open, put)
	case "delete":
		resp, err := request(http.MethodDelete, objects+"/"+url.PathEscape(key), nil)
		if err != nil {
			return result, err
		}
		return result, resp.Body.Close()
	default:
		result.Entries = []string{}
		params := url.Values{
			"prefix":     {key},
			"maxResults": {strconv.Itoa(MaxEntries)},
			"fields":     {"nextPageToken,items(name)"},
		}
		for {
			resp, err := request(http.MethodGet, objects+"?"+params.Encode(), nil)
			if err != nil {
				return result, err
			}
			if op.probe {
				return result, resp.Body.Close()
			}
			var page struct {
				Items []struct {
					Name string `json:"name"`
				} `json:"items"`
				Next string `json:"nextPageToken"`
			}
			err = json.NewDecoder(resp.Body).Decode(&page)
			resp.Body.Close()
			if err != nil {
				return result, err
			}
			for _, item := range page.Items {
				if !result.addEntry(op, strings.TrimPrefix(item.Name, c.Prefix+"/")) {
					return result, nil
				}
			}
			if page.Next == "" {
				return result, nil
			}
			params.Set("pageToken", page.Next)
		}
	}
}

func googleClient(ctx context.Context, c Connection, secret, scope string) (*http.Client, error) {
	if c.AuthMode == WorkloadIdentity {
		return google.DefaultClient(ctx, scope)
	}
	var serviceAccount struct {
		Type     string `json:"type"`
		Email    string `json:"client_email"`
		Key      string `json:"private_key"`
		KeyID    string `json:"private_key_id"`
		TokenURI string `json:"token_uri"`
		Universe string `json:"universe_domain"`
	}
	if err := json.Unmarshal(
		[]byte(secret),
		&serviceAccount,
	); err != nil || serviceAccount.Type != "service_account" ||
		serviceAccount.Email == "" || serviceAccount.Key == "" ||
		serviceAccount.TokenURI != googleTokenURL ||
		(serviceAccount.Universe != "" && serviceAccount.Universe != "googleapis.com") {
		return nil, errors.New("invalid Google Cloud service account credential")
	}
	config := jwt.Config{
		Email:        serviceAccount.Email,
		PrivateKey:   []byte(serviceAccount.Key),
		PrivateKeyID: serviceAccount.KeyID,
		TokenURL:     googleTokenURL,
		Scopes:       []string{scope},
	}
	return config.Client(ctx), nil
}
