package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/itsneel/runloom/sdk/go-auth/servicetls"
	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/api"
	"github.com/itsneel/runloom/auth/internal/config"
	"github.com/itsneel/runloom/auth/internal/consumer"
	"github.com/itsneel/runloom/auth/internal/invitations"
	"github.com/itsneel/runloom/auth/internal/store"
	observability "github.com/itsneel/runloom/sdk/go-observability"
)

type Runtime struct {
	Handler http.Handler
	close   func()
}

func (r *Runtime) Close() { r.close() }
func Serve(ctx context.Context, handler http.Handler) error {
	telemetry, err := observability.Start(ctx, "auth", config.Value("RUNLOOM_TELEMETRY_ENDPOINT"))
	if err != nil {
		return err
	}
	defer telemetry.Close()
	handler = telemetry.Wrap(handler)
	s := &http.Server{
		Addr:              config.FromEnv().APIAddress,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_ = s.Shutdown(c)
		case <-done:
		}
	}()
	err = servicetls.Mounted(config.Value("RUNLOOM_INTERNAL_MTLS_NAME")).Serve(s)
	close(done)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func NewRuntime(ctx context.Context, role string) (out *Runtime, err error) {
	if role != "auth" {
		return nil, fmt.Errorf("invalid service role")
	}
	cfg := config.FromEnv()
	repo, err := access.Open(
		ctx,
		cfg.DatabaseDriver,
		cfg.DatabaseURL,
		cfg.DatabaseName,
		cfg.DataDir,
	)
	if err != nil {
		return nil, fmt.Errorf("directory database unavailable")
	}
	defer func() {
		if err != nil {
			_ = repo.Close(context.Background())
		}
	}()
	trust, err := servicetoken.Open(role, config.Value)
	if err != nil {
		return nil, err
	}
	workflows, err := newClient(config.Value("RUNLOOM_WORKFLOWS_URL"), "auth", trust.Token)
	if err != nil {
		return nil, err
	}
	oidc := access.ConfigFromEnv()
	metadataRepo := repo
	providerReady := config.Value("RUNLOOM_KEYCLOAK_ADMIN_URL") != "" &&
		config.Value("RUNLOOM_KEYCLOAK_PROVISIONER_SECRET_FILE") != ""
	bootstrapPending := config.Value("RUNLOOM_LOCAL_ORGANIZATION_BOOTSTRAP_PENDING") == "true"
	if !providerReady && !bootstrapPending {
		return nil, fmt.Errorf("Keycloak organization directory provisioning must be configured")
	}
	keycloak := &access.KeycloakDirectory{
		BaseURL:    config.Value("RUNLOOM_KEYCLOAK_ADMIN_URL"),
		Realm:      oidc.Realm,
		ClientID:   config.Value("RUNLOOM_KEYCLOAK_PROVISIONER_CLIENT_ID"),
		SecretFile: config.Value("RUNLOOM_KEYCLOAK_PROVISIONER_SECRET_FILE"),
	}
	repo = access.WithKeycloakOrganizations(repo, keycloak)
	directory := &access.Directory{Repo: repo}
	verifier := access.NewOIDC(ctx, oidc)
	gateway := api.NewServiceGateway(
		directory,
		verifier,
		oidc,
		func(ctx context.Context, team string) (store.Backend, error) {
			return &Backend{Team: team, Workflows: workflows}, nil
		},
	)
	gateway.
		OrganizationEvents = func(ctx context.
		Context, org string,
	) (events []access.Event, err error) {
		err = workflows.call(ctx, "orgs/"+org+"/secrets/audit", struct{}{}, &events)
		return events, err
	}
	gateway.PlatformHealth = platformHealth
	gateway.SystemWorkflows = func(ctx context.Context, q api.SystemQuery, out any) error {
		return workflows.call(ctx, "system-workflows", q, out)
	}
	gateway.StepUpVerifier = access.NewStepUpOIDC(ctx, oidc)
	gateway.PlatformVerifier = access.NewPlatformOIDC(ctx, oidc)
	if providerReady {
		gateway.HasBootstrapRole = keycloak.HasPlatformBootstrapRole
	}
	audience := config.Value("RUNLOOM_EXECUTION_AUDIENCE")
	if audience == "" {
		audience = "runloom-execution"
	}
	gateway.ConsumerVerifier = consumer.NewVerifier(ctx, oidc.Issuer, oidc.JWKSURL, audience)
	if audience == oidc.ClientID {
		return nil, fmt.Errorf("execution and Studio audiences must differ")
	}
	if address := config.Value("RUNLOOM_KEYCLOAK_ADMIN_URL"); address != "" {
		if config.Value("RUNLOOM_KEYCLOAK_PROVISIONER_CLIENT_ID") == "" ||
			config.Value("RUNLOOM_KEYCLOAK_PROVISIONER_SECRET_FILE") == "" {
			return nil, fmt.Errorf("provisioner configuration incomplete")
		}
		provider := &consumer.Keycloak{
			BaseURL:    address,
			Realm:      oidc.Realm,
			ClientID:   config.Value("RUNLOOM_KEYCLOAK_PROVISIONER_CLIENT_ID"),
			SecretFile: config.Value("RUNLOOM_KEYCLOAK_PROVISIONER_SECRET_FILE"),
			Audience:   audience,
		}
		gateway.ConsumerProvider = provider
		directory.DeleteClient = provider.DeleteClient
	}
	if providerReady && config.Value("RUNLOOM_ORGANIZATION_DELETION_ENABLED") == "true" {
		// Allow a complete reconciliation cycle on other replicas before
		// sweeping away writes already in flight at the membership freeze.
		gateway.DeletionSweepDelay = time.Minute
		gateway.PurgeOrganization, err = organizationPurger(workflows)
		if err != nil {
			return nil, err
		}
	}
	mux := http.NewServeMux()
	mux.Handle("/internal/v1/", &Internal{Trust: trust, Directory: directory, Verifier: verifier})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]string{"service": "auth", "status": "ok"}, nil)
	})
	ready := func(w http.ResponseWriter, r *http.Request) {
		c, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		probeRepo := repo
		if !providerReady && bootstrapPending {
			probeRepo = metadataRepo
		} // Local setup provisions Keycloak after the first Helm rollout.
		if _, _, err := probeRepo.Read(c); err != nil {
			reply(w, nil, ErrUnavailable)
			return
		}
		reply(
			w,
			map[string]any{
				"service":         "auth",
				"database":        true,
				"database_driver": cfg.DatabaseDriver,
			},
			nil,
		)
	}
	mux.HandleFunc("GET /readyz", ready)
	mux.HandleFunc("GET /api/v1/health", ready)
	mux.Handle("/", gateway)
	mail, err := invitations.FromEnv()
	if err != nil {
		return nil, err
	}
	if config.Value("RUNLOOM_PROVISION_INVITED_USERS") == "true" {
		mail.PrepareAccount = keycloak.PrepareTeamInvite
	}
	mailCtx, stopMail := context.WithCancel(ctx)
	trust.Register(mailCtx, mux)
	mailDone := make(chan struct{})
	if mail.Host != "" {
		go func() { defer close(mailDone); invitations.Run(mailCtx, metadataRepo, mail.Send) }()
	} else {
		close(mailDone)
	}
	return &Runtime{
		Handler: mux,
		close: func() {
			stopMail()
			<-mailDone
			gateway.Close()
			_ = repo.Close(context.Background())
		},
	}, nil
}
