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
