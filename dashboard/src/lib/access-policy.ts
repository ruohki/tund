import "server-only";
import { hashPassword } from "./password";
import { isUuid } from "./requests";
import type { ProviderOption } from "./teams";
import { parseAllowList } from "./validate";

/** The access columns shared by domains and tunnel_preferences. */
export type AccessPolicy = {
  auth_mode: "none" | "password" | "oidc";
  auth_password_hash: string | null;
  auth_oidc_provider_id: string | null;
  auth_oidc_allow: string[];
};

/** Reads the fields of AccessFields; returns a message when something is missing or not allowed. */
export async function policyFromForm(
  fd: FormData,
  currentHash: string | null,
  providers: () => Promise<ProviderOption[]>,
): Promise<AccessPolicy | string> {
  const open: AccessPolicy = { auth_mode: "none", auth_password_hash: null, auth_oidc_provider_id: null, auth_oidc_allow: [] };
  switch (String(fd.get("mode") ?? "none")) {
    case "none":
      return open;
    case "password": {
      const password = String(fd.get("password") ?? "");
      if (!password && !currentHash) return "Set a password visitors will need to enter.";
      if (password && password.length < 6) return "Use at least 6 characters for the visitor password.";
      return { ...open, auth_mode: "password", auth_password_hash: password ? await hashPassword(password) : currentHash };
    }
    case "oidc": {
      const providerId = String(fd.get("provider") ?? "");
      if (!isUuid(providerId)) return "Choose an identity provider.";
      if (!(await providers()).some((o) => o.id === providerId)) return "That identity provider isn't available here.";
      const allow = parseAllowList(String(fd.get("allow") ?? ""));
      if (allow.error) return allow.error;
      return { ...open, auth_mode: "oidc", auth_oidc_provider_id: providerId, auth_oidc_allow: allow.entries };
    }
  }
  return "Unknown access mode.";
}
