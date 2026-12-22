// Copyright (c) Tailscale Inc & contributors
// SPDX-License-Identifier: BSD-3-Clause

package ipnlocal

import (
	"testing"

	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnauth"
)

// TestCheckIPNConnectionAllowedProcessUser: a node daemon started by a plain
// user can load state whose profile belongs to the admin who ran it elevated
// before. Its own user must still be able to use the CLI (status/up), or the
// launcher never gets past "bringing up". Any OTHER user must stay blocked:
// the exception is only for the account the daemon itself runs as.
func TestCheckIPNConnectionAllowedProcessUser(t *testing.T) {
	b := newTestLocalBackend(t)
	b.mu.Lock()
	b.pm.SetCurrentUserID("S-1-5-21-admin")
	b.mu.Unlock()

	old := processUserID
	t.Cleanup(func() { processUserID = old })
	processUserID = func() ipn.WindowsUserID { return "S-1-5-21-plainuser" }

	if err := b.CheckIPNConnectionAllowed(&ipnauth.TestActor{UID: "S-1-5-21-plainuser"}); err != nil {
		t.Errorf("daemon's own user rejected: %v", err)
	}
	if err := b.CheckIPNConnectionAllowed(&ipnauth.TestActor{UID: "S-1-5-21-someoneelse"}); err == nil {
		t.Error("a third user was allowed; only the daemon's own user may bypass the profile owner")
	}
	if err := b.CheckIPNConnectionAllowed(&ipnauth.TestActor{UID: "S-1-5-21-admin"}); err != nil {
		t.Errorf("profile owner rejected: %v", err)
	}
}

// TestCheckIPNConnectionAllowedSystemBootstrap: when tailscaled itself runs as
// SYSTEM (the `install-service` deployment), b.pm.CurrentUserID() stays ""
// forever because SetCurrentUser is never called for SYSTEM's own
// connections. Before this fix, that meant the FIRST other Windows user to
// connect (e.g. a plain `status` check) was silently let in and became the
// "current user" -- which then made the backend switch to that user's own
// (non-existent) profile and disconnect the tunnel SYSTEM had just enrolled.
// Any non-SYSTEM actor must be rejected outright while CurrentUserID is still
// unset, as long as the daemon process itself is SYSTEM.
func TestCheckIPNConnectionAllowedSystemBootstrap(t *testing.T) {
	b := newTestLocalBackend(t)
	// b.pm.CurrentUserID() is "" here: no profile has ever been claimed.

	old := processUserID
	t.Cleanup(func() { processUserID = old })
	processUserID = func() ipn.WindowsUserID { return "S-1-5-18" }

	if err := b.CheckIPNConnectionAllowed(&ipnauth.TestActor{LocalSystem: true, UID: "S-1-5-18"}); err != nil {
		t.Errorf("SYSTEM's own connection rejected: %v", err)
	}
	if err := b.CheckIPNConnectionAllowed(&ipnauth.TestActor{UID: "S-1-5-21-plainuser"}); err == nil {
		t.Error("a plain user's first-ever connection was allowed while SYSTEM owns the daemon; it should be rejected, not silently claim the profile")
	}
}
