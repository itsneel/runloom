package access

import (
	"context"
	"crypto/cipher"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/vaultstore"

	"github.com/itsneel/runloom/workflows/internal/configaccess"
)

type StoredSecret struct {
	Name   string `json:"name"`
	TeamID string `json:"team_id"`
	// LegacyOrigin is only used to decrypt records saved before origin restrictions were removed.
	LegacyOrigin string `json:"origin,omitempty"`
	UpdatedAt    string `json:"updated_at"`
	Ciphertext   string `json:"ciphertext"`
}

type SecretVault struct {
	Directory *Directory
	cipher    cipher.AEAD
}

// The 32-byte key is provisioned separately from the database and is never generated implicitly.
func NewSecretVault(d *Directory, file string) (*SecretVault, error) {
	if file == "" {
		return nil, nil
	}
	key, err := os.ReadFile(file)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("workflow secret key file must contain exactly 32 bytes")
	}
	defer clear(key)
	aead, err := vaultstore.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return &SecretVault{Directory: d, cipher: aead}, nil
}

var secretName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func (v *SecretVault) Put(ctx context.Context, actor User, org, team, name, value string) error {
	if !secretName.MatchString(name) || len(value) < 1 || len(value) > 8192 ||
		strings.ContainsAny(value, "\r\n\x00") {
		return invalid(
			"use a lowercase secret name starting with a letter (letters, digits and " +
				"hyphens, up to 64 characters) and a value of 1–8192 bytes without newlines " +
				"or NUL",
		)
	}
	key := team + "/" + name
	sealed := vaultstore.Seal(v.cipher, []byte(vaultstore.Secret(key, "")), []byte(value))
	return v.Directory.UpdateModule(ctx, "secrets", func(s *State) error {
		actualOrg, role := ConfigurationRole(ctx, *s, team, actor.ID)
		_, exists := s.Secrets[key]
		if !configaccess.Matches(ctx, exists) {
			return invalid(
				"resource existence changed; use the matching create or update operation",
			)
		}
		if org != actualOrg || (role != "admin" && (role != "editor" || exists)) {
			return ErrForbidden
		}
		if s.Secrets == nil {
			s.Secrets = map[string]StoredSecret{}
		}
		if !exists {
			if err := CheckCredentialLimit(
				"RUNLOOM_MAX_SECRETS_PER_TEAM",
				"secrets",
				s.Secrets,
				func(saved StoredSecret) bool { return saved.TeamID == team },
			); err != nil {
				return err
			}
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		s.Secrets[key] = StoredSecret{
			Name:       name,
			TeamID:     team,
			UpdatedAt:  now,
			Ciphertext: sealed,
		}
		s.Events = append(
			s.Events,
			Event{
				OrgID:     org,
				Actor:     actor.ID,
				Action:    "secret.saved",
				Target:    team + "/" + name,
				CreatedAt: now,
			},
		)
		return nil
	})
}

func (v *SecretVault) Resolve(ctx context.Context, team, name string) (string, error) {
	if v == nil || team == "" {
		return "", fmt.Errorf("workflow secrets are not configured")
	}
	s, _, err := v.Directory.Repo.Module("secrets").Read(ctx)
	if err != nil {
		return "", fmt.Errorf("secret storage unavailable")
	}
	key := team + "/" + name
	secret, ok := s.Secrets[key]
	if !ok || secret.TeamID != team {
		return "", fmt.Errorf("secret unavailable for this team")
	}
	value, err := vaultstore.Open(
		v.cipher,
		secret.Ciphertext,
		[]byte(vaultstore.Secret(key, secret.LegacyOrigin)),
	)
	if err != nil {
		return "", fmt.Errorf("secret cannot be decrypted")
	}
	return string(value), nil
}

// SealWebhook isolates signing keys and protected delivery records from named workflow secrets.
func (v *SecretVault) SealWebhook(team, id string, value []byte) (string, error) {
	if v == nil || team == "" || id == "" {
		return "", fmt.Errorf("webhook encryption unavailable")
	}
	return vaultstore.Seal(v.cipher, []byte(vaultstore.Webhook(team, id)), value), nil
}

func (v *SecretVault) OpenWebhook(team, id, value string) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("webhook encryption unavailable")
	}
	return vaultstore.Open(v.cipher, value, []byte(vaultstore.Webhook(team, id)))
}
