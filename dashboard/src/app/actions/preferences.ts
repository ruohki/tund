"use server";

import { refresh } from "next/cache";
import { policyFromForm } from "@/lib/access-policy";
import { requireUser } from "@/lib/auth";
import { db, notify } from "@/lib/db";
import { providerOptions } from "@/lib/teams";
import { preferredDomainOptions } from "@/lib/tunnel-preferences";
import type { FormState } from "./auth";

/** Saves what HTTP tunnels use when the CLI names no hostname or no access policy. */
export async function saveTunnelPreferencesAction(_: FormState, fd: FormData): Promise<FormState> {
  const user = await requireUser();
  const choice = String(fd.get("address") ?? "static");
  let address = choice;
  let hostname = "";
  if (choice !== "static" && choice !== "random") {
    const domain = (await preferredDomainOptions(user.id)).find((o) => o.id === choice);
    if (!domain) return { error: "Choose one of the listed addresses." };
    address = "domain";
    hostname = domain.hostname;
    if (hostname.startsWith("*.") && fd.get("naming") === "fixed") {
      const label = String(fd.get("label") ?? "").trim().toLowerCase();
      if (!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label)) {
        return { error: "Name: use a-z, 0-9 and dashes (up to 63 characters)." };
      }
      hostname = label + hostname.slice(1);
      // The name may be a domain of its own, with other owners or settings.
      const [own] = await db()`select 1 from domains where hostname = ${hostname}`;
      if (own) return { error: `${hostname} was added as a domain of its own. Choose that one, or pick another name.` };
    }
  }
  const [current] = await db()`select auth_password_hash from tunnel_preferences where user_id = ${user.id}`;
  const policy = await policyFromForm(fd, (current?.auth_password_hash as string) ?? null, () => providerOptions(user.id, null));
  if (typeof policy === "string") return { error: policy };
  const row = { user_id: user.id, address, hostname, ...policy, updated_at: new Date() };
  await db()`
    insert into tunnel_preferences ${db()(row)}
    on conflict (user_id) do update set ${db()(row, "address", "hostname", "auth_mode", "auth_password_hash", "auth_oidc_provider_id", "auth_oidc_allow", "updated_at")}`;
  await notify("tund_config", { kind: "preferences", id: user.id });
  refresh();
  return { ok: "Saved. The address applies the next time a tunnel starts, the sign-in right away." };
}
