package chat

import (
	"bytes"
	"crypto/subtle"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/assistant/internal/config"
	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
)

type organizationPurge struct {
	OrgID      string   `json:"org_id"`
	TeamIDs    []string `json:"team_ids"`
	AccountIDs []string `json:"account_ids"`
}

func (p organizationPurge) valid() bool {
	validID := func(value string) bool {
		id, err := uuid.Parse(value)
		return err == nil && id != uuid.Nil && id.String() == value
	}
	if !validID(p.OrgID) {
		return false
	}
	for _, team := range p.TeamIDs {
		if !validID(team) {
			return false
		}
	}
	for _, account := range p.AccountIDs {
		id, ok := strings.CutPrefix(account, "runloom-sa-")
		if !ok || !validID(id) {
			return false
		}
	}
	return true
}

func (s *Server) purgeOrganization(w http.ResponseWriter, r *http.Request) {
	if config.Value("RUNLOOM_ORGANIZATION_DELETION_ENABLED") != "true" ||
		r.Header.Get("X-Runloom-Service") != "auth" {
		failure(w, ErrForbidden)
		return
	}
	// Only Auth and Assistant mount this credential. Re-read the projected
	// file for each purge so rotation takes effect without restarting.
	token, err := runloomauth.Bearer(r)
	if err != nil {
		failure(w, ErrUnauthorized)
		return
	}
	secret, err := os.ReadFile(config.Value("RUNLOOM_ASSISTANT_PURGE_TOKEN_FILE"))
	secret = bytes.TrimSpace(secret)
	if err != nil || len(secret) < 32 || subtle.ConstantTimeCompare(secret, []byte(token)) != 1 {
		failure(w, ErrUnauthorized)
		return
	}
	var p organizationPurge
	if !decodeLimited(w, r, &p, 4<<20) {
		return
	}
	if !p.valid() {
		respond(
			w,
			http.StatusBadRequest,
			map[string]string{"detail": "Invalid organization purge."},
		)
		return
	}
	if err := s.Store.purgeOrganization(r.Context(), p.OrgID); err != nil {
		failure(w, err)
		return
	}
	respond(w, http.StatusOK, struct{}{})
}
