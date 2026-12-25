package server

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"tund/internal/protocol"
)

// Tunnel preferences: the address and access policy an account chose in the
// dashboard for HTTP tunnels whose client names none (docs/SPEC.md "Tunnel
// preferences").

const (
	addressStatic = "static" // the default static hostname
	addressRandom = "random" // a random name under the base domain
	addressDomain = "domain" // Hostname
)

// Preferences are an account's tunnel preferences.
type Preferences struct {
	Address  string
	Hostname string // addressDomain: a hostname, or "*.parent" for a random name under it
	Auth     Policy
}

// Preferences loads an account's tunnel preferences. A single sign-on
// provider the account may no longer use is left out, so it fails closed.
func (s *Store) Preferences(ctx context.Context, userID string) (*Preferences, error) {
	var d Domain // the same access columns as a domain
	p := Preferences{Address: addressStatic}
	err := s.pool.QueryRow(ctx, `
		select tp.address, tp.hostname, tp.auth_mode, coalesce(tp.auth_password_hash, ''), tp.auth_oidc_allow,
			coalesce((select op.id::text from oidc_providers op where op.id = tp.auth_oidc_provider_id
				and ((op.team_id is null and op.user_id = tp.user_id)
					or op.team_id in (select team_id from team_members where user_id = tp.user_id))), '')
		from tunnel_preferences tp where tp.user_id = $1`, userID).
		Scan(&p.Address, &p.Hostname, &d.AuthMode, &d.AuthPasswordHash, &d.AuthOIDCAllow, &d.AuthOIDCProviderID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	p.Auth = domainPolicy(&d)
	return &p, nil
}

// claimPreferred claims the hostname the account prefers. claimed is false
// when the preference doesn't cover this bind (a one-off name was asked for,
// and the preferred hostname isn't under a wildcard).
func (s *Server) claimPreferred(ctx context.Context, acct Account, b *protocol.Bind, t *Tunnel, pref *Preferences) (d *Domain, claimed bool, err error) {
	host := pref.Hostname
	parent, wildcard := strings.CutPrefix(host, "*.")
	if wildcard {
		host = randomLabel() + "." + parent
	}
	// The same checks as for --domain: membership, verification, approval, plan.
	host, d, err = s.resolveExplicit(ctx, acct.UserID, &protocol.Bind{Hostname: host})
	if err == nil && d == nil {
		err = bindError(pref.Hostname + " is no longer one of your or your teams' hostnames")
	}
	if err != nil {
		var be bindError
		if errors.As(err, &be) {
			err = bindError("your preferred domain " + pref.Hostname + " can't be used: " + string(be) +
				" (change it in the dashboard under Domains, or pass --subdomain or --domain)")
		}
		return nil, false, err
	}
	underWildcard := strings.HasPrefix(d.Hostname, "*.")
	if !wildcard {
		if b.Random && !underWildcard {
			return nil, false, nil
		}
		if !b.Random {
			t.Hostname = host
			err := s.claim(t, acct)
			if err == nil {
				return d, true, nil
			}
			if b.Pool || !underWildcard {
				var be bindError
				if errors.As(err, &be) && !b.Pool {
					err = bindError(string(be) + "; it is your preferred domain: stop that tunnel, or pass --random, --subdomain or --domain")
				}
				return nil, false, err
			}
			// Taken, e.g. by the account's other tunnel: a random name next to it.
		}
	} else if b.Pool {
		return nil, false, bindError("a load-balanced tunnel (--pool) needs a fixed hostname, and your preferred domain " + pref.Hostname + " gives random names: pass --subdomain or --domain")
	}

	fixed := host
	try := func(label string) (bool, error) {
		h := label + d.Hostname[1:]
		if !wildcard && h == fixed {
			return false, nil // reserved for tunnels that didn't ask for a one-off name
		}
		// Another domain row may own this very name.
		switch got, err := s.store.ResolveDomain(ctx, h); {
		case err != nil && !errors.Is(err, errNotFound):
			return false, err
		case err != nil || got.ID != d.ID:
			return false, nil
		}
		t.Hostname = h
		return s.claim(t, acct) == nil, nil
	}
	if label := strings.ToLower(strings.TrimSpace(b.Subdomain)); b.Auto && validLabel(label) {
		if ok, err := try(label); ok || err != nil {
			return d, ok, err
		}
	}
	for range 20 {
		if ok, err := try(randomLabel()); ok || err != nil {
			return d, ok, err
		}
	}
	return nil, false, errors.New("could not find a free random name under " + d.Hostname)
}
