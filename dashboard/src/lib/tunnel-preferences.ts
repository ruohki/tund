import "server-only";
import { db } from "./db";

// What HTTP tunnels get when the CLI names no hostname or no access policy
// (docs/SPEC.md "Tunnel preferences"); the server reads the same row.

export type PreferredDomain = { id: string; hostname: string; teamName: string | null };

export type TunnelPreferences = {
  address: "static" | "random" | "domain";
  /** The chosen domain, "" when address isn't "domain" or it is no longer usable. */
  domainId: string;
  /** Under a wildcard: the fixed name, "" for random ones. */
  label: string;
  /** As stored, to name a domain that is gone. */
  hostname: string;
  authMode: string;
  hasPassword: boolean;
  providerId: string;
  allow: string[];
};

/** Verified custom domains of the user, and all usable hostnames of their teams. */
export async function preferredDomainOptions(userId: string): Promise<PreferredDomain[]> {
  const rows = await db()`
    select d.id, d.hostname, t.name as team_name from domains d left join teams t on t.id = d.team_id
    where d.verified_at is not null and d.approval = 'approved'
      and ((d.team_id is null and d.user_id = ${userId} and d.kind = 'custom')
           or d.team_id in (select team_id from team_members where user_id = ${userId}))
    order by t.name nulls first, d.hostname`;
  return rows.map((r) => ({ id: r.id as string, hostname: r.hostname as string, teamName: (r.team_name as string) ?? null }));
}

export async function loadTunnelPreferences(userId: string, options: PreferredDomain[]): Promise<TunnelPreferences> {
  const [r] = await db()`select * from tunnel_preferences where user_id = ${userId}`;
  const hostname = (r?.hostname as string) ?? "";
  // The most specific domain wins, as on the server.
  const exact = options.find((o) => o.hostname === hostname);
  const parent = exact || !hostname ? undefined : options.find((o) => o.hostname === `*${hostname.slice(hostname.indexOf("."))}`);
  return {
    address: (r?.address as TunnelPreferences["address"]) ?? "static",
    domainId: (exact ?? parent)?.id ?? "",
    label: parent ? hostname.slice(0, hostname.indexOf(".")) : "",
    hostname,
    authMode: (r?.auth_mode as string) ?? "none",
    hasPassword: Boolean(r?.auth_password_hash),
    providerId: (r?.auth_oidc_provider_id as string) ?? "",
    allow: (r?.auth_oidc_allow as string[]) ?? [],
  };
}
