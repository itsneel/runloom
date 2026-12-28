package services

import (
	"context"
	"time"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/config"
	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"
)

func organizationPurger(
	workflows *Client,
) (func(context.Context, access.OrganizationTarget) error, error) {
	management, err := newClient(config.Value("RUNLOOM_MANAGEMENT_URL"), "auth", workflows.token)
	if err != nil {
		return nil, err
	}
	owners := []*Client{workflows, management}
	if endpoint := config.Value("RUNLOOM_ASSISTANT_URL"); endpoint != "" {
		path := config.Value("RUNLOOM_ASSISTANT_PURGE_TOKEN_FILE")
		if _, err = servicetoken.StaticToken(path); err != nil {
			return nil, err
		}
		assistant, err := newClient(endpoint, "auth", func() string {
			token, err := servicetoken.StaticToken(path)
			if err != nil {
				return ""
			}
			return token
		})
		if err != nil {
			return nil, err
		}
		owners = append(owners, assistant)
	}
	return func(ctx context.Context, target access.OrganizationTarget) error {
		payload := struct {
			Org      string   `json:"org_id"`
			Teams    []string `json:"team_ids"`
			Accounts []string `json:"account_ids"`
		}{target.ID, target.TeamIDs, target.AccountIDs}
		for _, owner := range owners {
			// Allow longer than a directory lookup for a large team, without
			// changing the timeout of the shared Workflows client.
			client := *owner
			httpClient := *owner.HTTP
			httpClient.Timeout = 25 * time.Second
			client.HTTP = &httpClient
			if err := client.call(ctx, "organization-purge", payload, &struct{}{}); err != nil {
				return err
			}
		}
		return nil
	}, nil
}
