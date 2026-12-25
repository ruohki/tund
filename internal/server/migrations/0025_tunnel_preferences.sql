-- What an account's HTTP tunnels get when the client names no hostname or no
-- access policy (docs/SPEC.md "Tunnel preferences"). No row: address 'static',
-- auth 'none'.
create table tunnel_preferences (
  user_id               uuid primary key references users(id) on delete cascade,
  -- static: the default static hostname; random: a random name under the base
  -- domain; domain: hostname, which may be a wildcard ("*.dev.example.com":
  -- a random name under it). The hostname is kept when its domain goes away:
  -- binds are then refused instead of landing on an unprotected name.
  address               text not null default 'static' check (address in ('static', 'random', 'domain')),
  hostname              text not null default '',
  -- For hostnames without access settings of their own.
  auth_mode             text not null default 'none' check (auth_mode in ('none', 'password', 'oidc')),
  auth_password_hash    text,
  -- Set null when the provider goes away: the edge then fails closed.
  auth_oidc_provider_id uuid references oidc_providers(id) on delete set null,
  auth_oidc_allow       text[] not null default '{}',
  updated_at            timestamptz not null default now(),
  check ((address = 'domain') = (hostname <> ''))
);
