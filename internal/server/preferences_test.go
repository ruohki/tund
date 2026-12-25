package server

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/yamux"

	"tund/internal/protocol"
)

// Runs against a real database: TUND_TEST_DATABASE_URL=postgres://… go test ./internal/server -run PreferencesPostgres
func TestPreferencesPostgres(t *testing.T) {
	dsn := os.Getenv("TUND_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TUND_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := OpenStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := st.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	insert := func(sql string, args ...any) (id string) {
		t.Helper()
		if err := st.pool.QueryRow(ctx, sql+` returning id::text`, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec(`delete from users where email like 'pref-%@example.com'`)
	exec(`delete from teams where slug = 'pref-test'`)
	admin := insert(`insert into users (email, password_hash, is_admin, email_verified_at) values ('pref-admin@example.com', 'x', true, now())`)
	uid := insert(`insert into users (email, password_hash, is_admin, email_verified_at) values ('pref-user@example.com', 'x', true, now())`)
	team := insert(`insert into teams (name, slug, created_by) values ('Pref', 'pref-test', $1)`, admin)
	defer exec(`delete from users where id in ($1, $2)`, admin, uid)
	defer exec(`delete from teams where id = $1`, team)
	join := func() { exec(`insert into team_members (team_id, user_id, role) values ($1, $2, 'member')`, team, uid) }
	leave := func() { exec(`delete from team_members where user_id = $1`, uid) }
	join()
	idp := insert(`insert into oidc_providers (user_id, team_id, name, slug, issuer, client_id) values ($1, $2, 'ID', 'id', 'https://id.example', 'c')`, admin, team)
	wild := insert(`insert into domains (user_id, team_id, hostname, kind, verified_at, auth_mode, auth_oidc_provider_id, auth_oidc_allow)
		values ($1, $2, '*.demo.pref.example', 'custom', now(), 'oidc', $3, '{@pref.example}')`, admin, team, idp)
	insert(`insert into domains (user_id, team_id, hostname, kind, verified_at) values ($1, $2, 'one.pref.example', 'custom', now())`, admin, team)

	cfg := movedConfig()
	s, err := New(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	defer a.Close()
	mux, err := yamux.Server(a, protocol.YamuxConfig())
	if err != nil {
		t.Fatal(err)
	}
	peer, err := yamux.Client(b, protocol.YamuxConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	as := &AgentSession{Account: Account{UserID: uid, IsAdmin: true, Trusted: true, EmailVerified: true}, srv: s, mux: mux, tunnels: map[string]*Tunnel{}}
	as.ID = insert(`insert into agent_sessions (user_id) values ($1)`, uid)

	n := 0
	bind := func(b protocol.Bind) (*Tunnel, error) {
		n++
		b.LocalAddr = "http://localhost:3000"
		tun, _, err := as.createTunnel(ctx, protocol.Message{ID: strings.Repeat("x", n), Bind: &b})
		return tun, err
	}
	drop := func(tuns ...*Tunnel) {
		for _, tun := range tuns {
			s.releaseTunnel(tun)
			st.EndTunnel(ctx, tun.ID)
		}
	}
	prefer := func(address, hostname, mode string, provider any) {
		t.Helper()
		exec(`insert into tunnel_preferences (user_id, address, hostname, auth_mode, auth_oidc_provider_id, auth_oidc_allow) values ($1, $2, $3, $4, $5, '{@me.example}')
			on conflict (user_id) do update set address = excluded.address, hostname = excluded.hostname, auth_mode = excluded.auth_mode, auth_oidc_provider_id = excluded.auth_oidc_provider_id`,
			uid, address, hostname, mode, provider)
	}
	must := func(b protocol.Bind) *Tunnel {
		t.Helper()
		tun, err := bind(b)
		if err != nil {
			t.Fatalf("bind %+v: %v", b, err)
		}
		return tun
	}
	refused := func(b protocol.Bind, want string) {
		t.Helper()
		if tun, err := bind(b); err == nil {
			t.Errorf("bind %+v got %s, want an error with %q", b, tun.Hostname, want)
			drop(tun)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("bind %+v: %v, want %q", b, err, want)
		}
	}
	const base, demo = ".t.tund.example", ".demo.pref.example"

	// Random names under the team's wildcard, with the domain's sign-in.
	prefer("domain", "*"+demo, "none", nil)
	tun := must(protocol.Bind{})
	if label := strings.TrimSuffix(tun.Hostname, demo); label == tun.Hostname || label == "*" || tun.Static || tun.TeamID != team {
		t.Errorf("wildcard: %+v", tun)
	}
	if p := tun.Policy(); p.Mode != "oidc" || p.ProviderID != idp || len(p.Allow) != 1 || p.Allow[0] != "@pref.example" {
		t.Errorf("wildcard policy: %+v", p)
	}
	drop(tun)
	// The client's remembered label comes back, also for one-off names.
	for _, random := range []bool{false, true} {
		if tun = must(protocol.Bind{Subdomain: "calm-owl-7", Auto: true, Random: random}); tun.Hostname != "calm-owl-7"+demo {
			t.Errorf("remembered (random %v): %s", random, tun.Hostname)
		}
		drop(tun)
	}
	if tun = must(protocol.Bind{Subdomain: "mine"}); tun.Hostname != "mine"+base {
		t.Errorf("--subdomain: %s", tun.Hostname)
	}
	drop(tun)
	refused(protocol.Bind{Pool: true}, "needs a fixed hostname")

	// A fixed name under it; a second tunnel gets a random one next to it.
	prefer("domain", "app"+demo, "none", nil)
	first, second := must(protocol.Bind{}), must(protocol.Bind{})
	if first.Hostname != "app"+demo || !first.Static || second.Hostname == first.Hostname || !strings.HasSuffix(second.Hostname, demo) || second.Static {
		t.Errorf("fixed: %s (static %v), then %s (static %v)", first.Hostname, first.Static, second.Hostname, second.Static)
	}
	drop(first, second)
	if tun = must(protocol.Bind{Random: true, Subdomain: "app", Auto: true}); tun.Hostname == "app"+demo || !strings.HasSuffix(tun.Hostname, demo) {
		t.Errorf("--random must not take the fixed name: %s", tun.Hostname)
	}
	drop(tun)

	// A single host: no fallback while it is in use.
	prefer("domain", "one.pref.example", "oidc", idp)
	tun = must(protocol.Bind{})
	if p := tun.Policy(); tun.Hostname != "one.pref.example" || p.Mode != "oidc" || p.Allow[0] != "@me.example" {
		t.Errorf("single host: %s %+v", tun.Hostname, p)
	}
	refused(protocol.Bind{}, "it is your preferred domain")
	drop(tun)

	// Random under the base domain, with the preferred sign-in, or --public.
	prefer("random", "", "oidc", idp)
	tun = must(protocol.Bind{})
	pub := must(protocol.Bind{Auth: &protocol.Auth{Mode: "none"}})
	if !strings.HasSuffix(tun.Hostname, base) || tun.Static || tun.Policy().Mode != "oidc" || pub.Policy().Mode != "none" {
		t.Errorf("random: %s %+v; public %+v", tun.Hostname, tun.Policy(), pub.Policy())
	}
	// Changing the preference reaches live tunnels, except where flags decide.
	s.reg.Activate(tun)
	prefer("random", "", "none", nil)
	s.onConfigChange(`{"kind":"preferences","id":"` + uid + `"}`)
	if tun.Policy().Mode != "none" {
		t.Errorf("live policy: %+v", tun.Policy())
	}
	prefer("random", "", "oidc", idp)
	s.onConfigChange(`{"kind":"preferences","id":"` + uid + `"}`)
	if tun.Policy().Mode != "oidc" || pub.Policy().Mode != "none" {
		t.Errorf("live policy: %+v; public %+v", tun.Policy(), pub.Policy())
	}
	drop(tun, pub)

	// Without the membership neither the provider nor the domain work, and
	// nothing opens up.
	leave()
	if tun = must(protocol.Bind{}); tun.Policy().Mode != "oidc" || tun.Policy().ProviderID != "" {
		t.Errorf("provider of a team left: %+v", tun.Policy())
	}
	drop(tun)
	prefer("domain", "*"+demo, "none", nil)
	refused(protocol.Bind{}, "your preferred domain *.demo.pref.example can't be used")
	join()
	exec(`update domains set verified_at = null where id = $1`, wild)
	refused(protocol.Bind{Random: true}, "is not verified yet")
	exec(`delete from domains where id = $1`, wild)
	refused(protocol.Bind{}, "can't be used")

	// No preferences: the default static hostname, as before.
	exec(`delete from tunnel_preferences where user_id = $1`, uid)
	tun = must(protocol.Bind{})
	if !strings.HasSuffix(tun.Hostname, base) || tun.Policy().Mode != "none" {
		t.Errorf("no preferences: %s %+v", tun.Hostname, tun.Policy())
	}
	drop(tun)
}
