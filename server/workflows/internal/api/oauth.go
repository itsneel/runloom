package api

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/configaccess"
	"github.com/itsneel/runloom/workflows/internal/dbnode"
)

func (g *Gateway) oauthAction(
	w http.ResponseWriter,
	r *http.Request,
	c dbnode.Connection,
	role string,
) {
	if r.Method != "POST" || !c.Enabled {
		writeError(w, 400, errors.New("use an enabled OAuth connection"))
		return
	}
	if grant, ok := configaccess.Current(r.Context()); ok && grant.Machine {
		accessError(w, access.ErrForbidden)
		return
	}
	ctx := r.Context()
	m := access.OAuthManager{Vault: g.Secrets}
	team := r.PathValue("team")
	action := r.PathValue("action")
	if action == "test" {
		if _, err := m.Token(ctx, team, c.ID, c.OAuth.Origin); err != nil {
			writeError(
				w,
				400,
				errors.New("OAuth token unavailable. Check credentials or reconnect"),
			)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if role != "admin" {
		accessError(w, access.ErrForbidden)
		return
	}
	origin := r.Header.Get("Origin")
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || origin != u.Scheme+"://"+u.Host ||
		!(u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" ||
			u.Hostname() == "127.0.0.1")) {
		writeError(w, 400, errors.New("authorize from an HTTPS Studio origin or localhost"))
		return
	}
	callback := origin + "/oauth-callback.html"
	actor := principal(r).ID
	switch action {
	case "authorize":
		location, err := m.Authorize(ctx, team, c.ID, actor, callback)
		if err != nil {
			writeError(w, 409, errors.New("authorization unavailable, try again"))
			return
		}
		writeJSON(w, 200, map[string]string{"url": location})
	case "complete":
		var code access.OAuthCode
		if decodeJSON(w, r, &code) != nil {
			writeError(w, 400, errors.New("invalid authorization response"))
			return
		}
		code.Actor, code.Redirect = actor, callback
		if m.Complete(ctx, team, c.ID, c.OAuth.Origin, code) != nil {
			writeError(
				w,
				400,
				errors.New("authorization expired or failed. Reconnect to try again"),
			)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		http.NotFound(w, r)
	}
}
