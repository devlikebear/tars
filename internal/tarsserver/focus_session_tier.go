package tarsserver

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/serverauth"
)

// The task's tier (POST /v1/focus/pipelines and /v1/focus/queue "tier",
// `tars task start --tier`): stored as the new session's tier pin, so every
// turn the pipeline sends without a tier of its own — plan, build, review,
// PR — runs on it. An execution tier (exec_tier) still sends the execution
// turns on its own tier. Only an admin at this computer may ask for it: a
// tier spends the owner's money, and a phone never reaches it
// (checkDeviceCreate).

// errFocusTierNotAtDesk refuses a tier from anyone but an admin at the desk.
var errFocusTierNotAtDesk = errors.New("tier can only be chosen at this computer, with the admin token")

// focusTierAllowed reports whether r may carry a tier.
func focusTierAllowed(r *http.Request) bool {
	return serverauth.RoleFromRequest(r) == serverauth.RoleAdmin && serverauth.IsDeskRequest(r)
}

// refuseFocusTier writes the 403 and returns true when req asks for a tier
// r may not choose.
func refuseFocusTier(w http.ResponseWriter, r *http.Request, req focusCreateRequest) bool {
	if strings.TrimSpace(req.Tier) == "" || focusTierAllowed(r) {
		return false
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": errFocusTierNotAtDesk.Error()})
	return true
}

// checkSessionTier validates the request's tier: a known tier name that is
// configured. "" is no tier.
func (d *focusDriver) checkSessionTier(req focusCreateRequest) (string, int, error) {
	raw := strings.TrimSpace(req.Tier)
	if raw == "" {
		return "", 0, nil
	}
	tier, err := llm.ParseTier(raw)
	if err != nil {
		return "", http.StatusBadRequest, fmt.Errorf("tier: %w", err)
	}
	if d == nil || d.tierKind == nil {
		return "", http.StatusServiceUnavailable, errors.New("tiers are unavailable")
	}
	if _, err := d.tierKind(tier.String()); err != nil {
		return "", http.StatusBadRequest, fmt.Errorf("tier: %w", err)
	}
	return tier.String(), 0, nil
}
