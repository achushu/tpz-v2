package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"tpz/internal/auth"
	"tpz/internal/command"
	"tpz/internal/domain"
	"tpz/internal/store"
)

type resetRequest struct {
	ID       string `json:"id"`
	Password string `json:"password"`
}

// serveReset resets the competition (13.10) for a signed-in organizer who
// gives the account's password (21.9): a session alone, which may be open on
// a laptop its organizer has walked away from, is not enough to discard a
// day's judging. It is the one way a reset is taken; a connection that sends
// the command is refused (handleCommand), because the password cannot travel
// in a payload, which the log keeps (21.6).
//
// The password is checked before anything else is done, and a wrong one
// counts against the host as a sign-in that did not succeed does. The reset
// itself is the ordinary command, issued here as the organizer with the
// identifier the client chose, so that a request sent twice resets once
// (16.6) and the audit trail names who did it (18.1).
func (g *Server) serveReset(w http.ResponseWriter, r *http.Request) {
	var c resetRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&c); err != nil || c.ID == "" {
		writeError(w, http.StatusBadRequest, "an identifier and the password expected")
		return
	}
	host := remoteHost(r.RemoteAddr)
	if ok, wait := g.signIns.Allow(host, time.Now()); !ok {
		seconds := int(wait/time.Second) + 1
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("too many passwords from this device were wrong; try again in %d seconds", seconds))
		return
	}
	user, _ := r.Context().Value(userKey{}).(string)
	switch err := auth.Check(r.Context(), g.store, user, c.Password); {
	case errors.Is(err, auth.ErrBadCredential):
		// Not 401, which is what a request without a session gets.
		writeError(w, http.StatusForbidden, "the password is wrong")
		return
	case err != nil:
		g.Logf("reset: checking the password: %v", err)
		writeError(w, http.StatusInternalServerError, "the server could not check the password; nothing was reset. Try again")
		return
	}
	g.signIns.Succeeded(host)
	payload, _ := json.Marshal(&domain.CompetitionReset{Confirm: domain.Confirmed})
	ans := g.handler.Handle(r.Context(), command.Envelope{
		ID: c.ID, Actor: store.Actor{Kind: store.ActorUser, ID: user},
		Kind: domain.KindCompetitionReset, Target: "competition", Payload: payload,
	})
	if !ans.Accepted {
		status := http.StatusConflict
		if ans.Code == command.CodeInternal {
			status = http.StatusInternalServerError
		}
		writeError(w, status, ans.Message)
		return
	}
	g.Logf("organizer %s reset the competition from %s", user, host)
	g.settleOffice()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
