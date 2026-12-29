package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const EditLeaseTTL = 90 * time.Second

var (
	ErrEditLocked = errors.New("workflow is locked by another editing session")
	ErrEditLease  = errors.New(
		"editing session expired or is no longer owned; reload before editing",
	)
)

// Stored only in team metadata; never serialize this record into public responses.
type EditLease struct {
	Owner     string    `json:"owner" bson:"owner"`
	Name      string    `json:"name" bson:"name"`
	Token     string    `json:"token" bson:"token"`
	ExpiresAt time.Time `json:"expires_at" bson:"expires_at"`
	Operation string    `json:"operation,omitempty" bson:"operation,omitempty"`
	Ephemeral bool      `json:"ephemeral,omitempty" bson:"ephemeral,omitempty"`
}

type EditLockStatus struct {
	DebugLease string     `json:"-" bson:"-"`
	Locked     bool       `json:"locked"`
	Owner      string     `json:"owner,omitempty"`
	OwnerName  string     `json:"owner_name,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	Writing    bool       `json:"writing"`
	TTLSeconds int        `json:"ttl_seconds"`
}

// DebugLeaseID binds a debugger to a browser lease without storing its bearer token.
func DebugLeaseID(token string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(token))) }

func leaseStatus(l EditLease) EditLockStatus {
	if l.Operation == "" && !l.ExpiresAt.After(time.Now()) {
		return EditLockStatus{}
	}
	return EditLockStatus{
		Locked: true, DebugLease: DebugLeaseID(l.Token),
		Owner:      l.Owner,
		OwnerName:  l.Name,
		ExpiresAt:  &l.ExpiresAt,
		Writing:    l.Operation != "",
		TTLSeconds: int(EditLeaseTTL.Seconds()),
	}
}

func (s *projectStore) EditLock(ctx context.Context, id string) (EditLockStatus, error) {
	if !projectDefinitionID.MatchString(id) {
		return EditLockStatus{}, ErrNotFound
	}
	c, _, err := s.read(ctx, "leases")
	return leaseStatus(c.EditLocks[id]), err
}

func (s *projectStore) ChangeEditLock(
	ctx context.Context,
	id, owner, name, token, action string,
) (EditLockStatus, error) {
	if !projectDefinitionID.MatchString(id) {
		return EditLockStatus{}, ErrNotFound
	}
	if _, err := uuid.Parse(token); err != nil || owner == "" {
		return EditLockStatus{}, ErrEditLease
	}
	if action != "release" {
		if err := s.requireActive(ctx, id); err != nil {
			return EditLockStatus{}, err
		}
	}
	var result EditLockStatus
	err := s.updateScope(ctx, "leases", func(c *ProjectCatalog) error {
		l := c.EditLocks[id]
		result = leaseStatus(l)
		owned := l.Owner == owner && l.Token == token
		switch action {
		case "acquire":
			if result.Locked && !owned {
				return ErrEditLocked
			}
			// Acquisition is idempotent only while the original session is live.
			// An expired token must not resurrect an old browser's unsaved content.
			if owned && !l.ExpiresAt.After(time.Now()) {
				return ErrEditLease
			}
		case "renew", "release":
			if !owned || !result.Locked || !l.ExpiresAt.After(time.Now()) {
				return ErrEditLease
			}
			if action == "release" {
				if l.Operation != "" {
					return ErrEditLocked
				}
				delete(c.EditLocks, id)
				result = EditLockStatus{}
				return nil
			}
		default:
			return fmt.Errorf("invalid edit lock action")
		}
		if c.EditLocks == nil {
			c.EditLocks = map[string]EditLease{}
		}
		if len(c.EditLocks) >= 10000 && l.Token == "" {
			for key, value := range c.EditLocks {
				if !leaseStatus(value).Locked {
					delete(c.EditLocks, key)
				}
			}
			if len(c.EditLocks) >= 10000 {
				return fmt.Errorf("too many editing sessions")
			}
		}
		l.Owner, l.Name, l.Token = owner, name, token
		l.ExpiresAt = time.Now().UTC().Add(EditLeaseTTL)
		c.EditLocks[id] = l
		result = leaseStatus(l)
		return nil
	})
	return result, err
}

// Configuration deletion and definition writes reserve operations in the same
// team CAS document. Open editing sessions alone do not block deletion.
const configurationDeleteID = "_configuration_delete" // outside the workflow ID grammar

var ErrConfigurationBusy = errors.New("workflow configuration is being changed; retry shortly")

func (s *projectStore) BeginConfigurationDelete(ctx context.Context) (func() error, error) {
	op := uuid.NewString()
	err := s.updateScope(ctx, "leases", func(c *ProjectCatalog) error {
		for _, l := range c.EditLocks {
			if l.Operation != "" {
				return ErrConfigurationBusy
			}
		}
		if c.EditLocks == nil {
			c.EditLocks = map[string]EditLease{}
		}
		c.EditLocks[configurationDeleteID] = EditLease{Operation: op, Ephemeral: true}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.finishOperation(ctx, configurationDeleteID, op), nil
}

// Reserve the whole mutation with CAS, not a check-then-write. A reservation
// never expires mid-write: delayed processes must not race a replacement editor.
// After an API crash during a write it deliberately fails closed; operators must
// stop writers and inspect the definition before clearing its operation record.
// Legacy API writes without a token get a single-operation lock only when no
// editor holds the workflow. The authenticated API is the mutation boundary.
func (s *projectStore) BeginDefinitionWrite(
	ctx context.Context,
	id, owner, token string,
) (func() error, error) {
	return s.reserveWrite(ctx, id, owner, token, false)
}

// Hold a team-wide write barrier only while checking dependencies and marking
// retirement. Otherwise a parent could be published between the scan and commit.
func (s *projectStore) BeginRetirement(
	ctx context.Context,
	id, owner, token string,
) (func() error, error) {
	return s.reserveWrite(ctx, id, owner, token, true)
}

func (s *projectStore) reserveWrite(
	ctx context.Context,
	id, owner, token string,
	exclusive bool,
) (func() error, error) {
	if !projectDefinitionID.MatchString(id) {
		return nil, ErrNotFound
	}
	op := uuid.NewString()
	err := s.updateScope(ctx, "leases", func(c *ProjectCatalog) error {
		if c.EditLocks[configurationDeleteID].Operation != "" {
			return ErrConfigurationBusy
		}
		l := c.EditLocks[id]
		if l.Operation != "" {
			return ErrEditLocked
		}
		if token != "" {
			if l.Token != token || l.Owner != owner || !l.ExpiresAt.After(time.Now()) {
				return ErrEditLease
			}
		} else {
			if leaseStatus(l).Locked {
				return ErrEditLocked
			}
			l = EditLease{
				Owner:     owner,
				Name:      owner,
				Token:     op,
				Ephemeral: true,
				ExpiresAt: time.Now().UTC().Add(EditLeaseTTL),
			}
		}
		if c.EditLocks == nil {
			c.EditLocks = map[string]EditLease{}
		}
		if exclusive {
			for _, other := range c.EditLocks {
				if other.Operation != "" {
					return ErrConfigurationBusy
				}
			}
			c.EditLocks[configurationDeleteID] = EditLease{Operation: op, Ephemeral: true}
		}
		l.Operation = op
		c.EditLocks[id] = l
		return nil
	})
	if err != nil {
		return nil, err
	}
	finish := s.finishOperation(ctx, id, op)
	if err := s.requireActive(ctx, id); err != nil {
		return nil, errors.Join(err, finish())
	}
	return finish, nil
}

func (s *projectStore) finishOperation(ctx context.Context, id, op string) func() error {
	return func() error {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return s.updateScope(cleanup, "leases", func(c *ProjectCatalog) error {
			l := c.EditLocks[id]
			if l.Operation != op {
				return ErrEditLease
			}
			if c.EditLocks[configurationDeleteID].Operation == op {
				delete(c.EditLocks, configurationDeleteID)
			}
			if l.Ephemeral {
				delete(c.EditLocks, id)
			} else {
				l.Operation = ""
				c.EditLocks[id] = l
			}
			return nil
		})
	}
}
