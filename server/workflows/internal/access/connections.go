package access

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/itsneel/runloom/workflows/internal/configaccess"
	"github.com/itsneel/runloom/workflows/internal/dbnode"
)

type KnowledgeDocument struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	State   string    `json:"state"`
	Count   int       `json:"chunks"`
	Updated time.Time `json:"updated"`
}
type StoredConnection struct {
	Session    string                       `json:"oauth_session,omitempty"`
	Lease      string                       `json:"oauth_lease,omitempty"`
	LeaseUntil int64                        `json:"oauth_lease_until,omitempty"`
	Documents  map[string]KnowledgeDocument `json:"documents,omitempty"`
	TeamID     string                       `json:"team_id"`
	Connection dbnode.Connection            `json:"connection"`
	Ciphertext string                       `json:"ciphertext"`
}

func (v *SecretVault) PutConnection(
	ctx context.Context,
	u User,
	org, team string,
	c dbnode.Connection,
) error {
	if v == nil {
		return fmt.Errorf("connection vault is not configured")
	}
	if err := c.Validate(); err != nil {
		return invalid(err.Error())
	}
	key := team + "/" + c.ID
	return v.Directory.UpdateModule(ctx, "secrets", func(s *State) error {
		actual, role := ConfigurationRole(ctx, *s, team, u.ID)
		previous, exists := s.Connections[key]
		if !configaccess.Matches(ctx, exists) {
			return invalid(
				"resource existence changed; use the matching create or update operation",
			)
		}
		if actual != org || (role != "admin" && (role != "editor" || exists)) {
			return ErrForbidden
		}
		if c.OAuth != nil || previous.Connection.OAuth != nil {
			if grant, ok := configaccess.Current(ctx); ok && grant.Machine {
				return ErrForbidden
			}
			if role != "admin" {
				return ErrForbidden
			}
			if exists {
				if c.OAuth == nil || previous.Connection.OAuth == nil {
					return invalid("cannot change connection type")
				}
				old, next := *previous.Connection.OAuth, *c.OAuth
				old.Reconnect = false
				next.Reconnect = false
				if old != next {
					return invalid(
						"create a new connection to change OAuth endpoints, grant, client or scope",
					)
				}
			}
		}
		if exists && (previous.Connection.Vector() || c.Vector()) {
			old := previous.Connection
			if old.Provider != c.Provider || old.Host != c.Host || old.Port != c.Port ||
				old.Database != c.Database ||
				old.Username != c.Username {
				return invalid("create a new connection to change a vector destination")
			}
		}
		if exists && (previous.Connection.Provider == "slack") != (c.Provider == "slack") {
			return invalid("create a new connection to switch between Slack and a database")
		}
		if s.Connections == nil {
			s.Connections = map[string]StoredConnection{}
		}
		if !exists {
			slack := c.Provider == "slack"
			setting, resource := "RUNLOOM_MAX_DATABASE_CONNECTIONS_PER_TEAM", "database connections"
			if slack {
				setting, resource = "RUNLOOM_MAX_SLACK_CONNECTIONS_PER_TEAM", "Slack connections"
			}
			if err := CheckCredentialLimit(
				setting,
				resource,
				s.Connections,
				func(saved StoredConnection) bool {
					return saved.TeamID == team && (saved.Connection.Provider == "slack") == slack
				},
			); err != nil {
				return err
			}
		}
		ciphertext := previous.Ciphertext
		if c.Password != "" || !exists {
			if c.Password == "" {
				return invalid("password is required for a new connection")
			}
			nonce := make([]byte, v.cipher.NonceSize())
			if _, err := rand.Read(nonce); err != nil {
				return err
			}
			ciphertext = base64.StdEncoding.EncodeToString(
				v.cipher.Seal(nonce, nonce, []byte(c.Password), []byte("database:"+key)),
			)
		}
		// The optimistic update can retry. Never clear the captured input password
		// before a successful swap, or a concurrent update could lose a rotation.
		public := c.Public()
		if c.RootCAPEM == nil && c.TLS && (c.Provider == "postgres" || c.Provider == "supabase") {
			public.RootCAPEM = previous.Connection.RootCAPEM
		}
		if public.RootCAPEM != nil && *public.RootCAPEM == "" {
			public.RootCAPEM = nil
		}
		public.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if public.OAuth != nil {
			cfg := *public.OAuth
			cfg.Reconnect = cfg.Grant == "authorization_code"
			public.OAuth = &cfg
		}
		s.Connections[key] = StoredConnection{
			Documents:  previous.Documents,
			TeamID:     team,
			Connection: public,
			Ciphertext: ciphertext,
		}
		s.Events = append(
			s.Events,
			Event{
				OrgID:     org,
				Actor:     u.ID,
				Action:    "connection.saved",
				Target:    key,
				CreatedAt: public.UpdatedAt,
			},
		)
		return nil
	})
}

func (v *SecretVault) ResolveConnection(
	ctx context.Context,
	team, id string,
) (dbnode.Connection, error) {
	if v == nil || team == "" || !dbnode.ID.MatchString(id) {
		return dbnode.Connection{}, fmt.Errorf("connection is unavailable")
	}
	s, _, err := v.Directory.Repo.Module("secrets").Read(ctx)
	if err != nil {
		return dbnode.Connection{}, fmt.Errorf("connection storage unavailable")
	}
	key := team + "/" + id
	stored, ok := s.Connections[key]
	if !ok || stored.TeamID != team {
		return dbnode.Connection{}, fmt.Errorf("connection is unavailable for this team")
	}
	return v.decryptConnection(key, stored)
}

func (v *SecretVault) decryptConnection(
	key string,
	stored StoredConnection,
) (dbnode.Connection, error) {
	raw, err := base64.StdEncoding.DecodeString(stored.Ciphertext)
	if err != nil || len(raw) < v.cipher.NonceSize() {
		return dbnode.Connection{}, fmt.Errorf("connection credential cannot be decrypted")
	}
	value, err := v.cipher.Open(
		nil,
		raw[:v.cipher.NonceSize()],
		raw[v.cipher.NonceSize():],
		[]byte("database:"+key),
	)
	if err != nil {
		return dbnode.Connection{}, fmt.Errorf("connection credential cannot be decrypted")
	}
	c := stored.Connection
	c.Password = string(value)
	return c, nil
}
