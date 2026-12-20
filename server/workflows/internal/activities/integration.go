package activities

import (
	"context"
	"fmt"

	"go.temporal.io/sdk/temporal"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func (a *HTTP) Integration(
	ctx context.Context,
	input model.IntegrationInput,
) (map[string]any, error) {
	request, err := definition.BuildIntegration(input.Integration)
	if err != nil {
		return nil, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidIntegration", nil)
	}
	caller := a
	if input.Integration.ConnectionID != "" {
		caller = &HTTP{Secrets: a.SlackConnections, client: a.client}
	}
	output, err := caller.Call(ctx, model.HTTPActivityInput{TeamID: input.TeamID, Request: request})
	if err != nil {
		return nil, err
	}
	if err := definition.ValidateIntegrationResponse(
		input.Integration.Operation,
		output,
	); err != nil {
		return nil, temporal.NewNonRetryableApplicationError(
			err.Error(),
			"IntegrationRejected",
			nil,
		)
	}
	return output, nil
}

// SlackCredentials is used only by the two fixed Slack operations. Generic HTTP
// nodes continue to resolve named team secrets and cannot read connection tokens.
type SlackCredentials struct{ Vault *access.SecretVault }

func (s SlackCredentials) Resolve(ctx context.Context, team, id string) (string, error) {
	c, err := s.Vault.ResolveConnection(ctx, team, id)
	if err != nil || c.Provider != "slack" || !c.Enabled {
		return "", fmt.Errorf("Slack connection is unavailable")
	}
	return c.Password, nil
}

func (a *HTTP) TestSlack(ctx context.Context, team, id string) error {
	caller := HTTP{Secrets: a.SlackConnections, client: a.client}
	output, err := caller.Call(
		ctx,
		model.HTTPActivityInput{TeamID: team, Request: model.HTTPRequest{
			Method: "POST",
			URL:    "https://slack.com/api/auth.test",
			SecretHeaders: map[string]model.SecretHeader{
				"Authorization": {Secret: id, Prefix: "Bearer "},
			},
		}},
	)
	if err != nil {
		return fmt.Errorf("could not verify the Slack connection: %w", err)
	}
	body, _ := output["body"].(map[string]any)
	if body["ok"] != true {
		return fmt.Errorf(
			"Slack rejected the bot token; check that the app is installed and the token is active",
		)
	}
	return nil
}
