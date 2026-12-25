"use client";

import { useActionState, useState } from "react";
import { saveTunnelPreferencesAction } from "@/app/actions/preferences";
import type { PreferredDomain, TunnelPreferences } from "@/lib/tunnel-preferences";
import { cn, Field, FormMessage, inputClass, Select } from "@/components/ui";
import { SubmitButton, submitKeepingValues } from "@/components/client-ui";
import { AccessFields, type Provider } from "./domain-forms";

export function TunnelPreferencesForm({
  prefs,
  domains,
  providers,
  baseDomain,
  defaultHostname,
}: {
  prefs: TunnelPreferences;
  domains: PreferredDomain[];
  providers: Provider[];
  baseDomain: string;
  defaultHostname: string | null;
}) {
  const [state, action, pending] = useActionState(saveTunnelPreferencesAction, null);
  const [address, setAddress] = useState(prefs.address === "domain" ? prefs.domainId : prefs.address);
  const [naming, setNaming] = useState(prefs.label ? "fixed" : "random");
  const [label, setLabel] = useState(prefs.label);
  const [mode, setMode] = useState(prefs.authMode);

  const domain = domains.find((d) => d.id === address);
  const wildcard = domain?.hostname.startsWith("*.") ? domain.hostname.slice(1) : null;
  const gone = prefs.address === "domain" && !prefs.domainId;
  const option = (d: PreferredDomain) => ({ value: d.id, label: d.hostname });
  const teams = [...new Set(domains.flatMap((d) => (d.teamName ? [d.teamName] : [])))];
  const own = domains.filter((d) => !d.teamName);

  return (
    <form onSubmit={submitKeepingValues(action)} className="flex flex-col gap-5">
      {gone ? (
        <p role="alert" className="rounded-md border border-line bg-danger-wash px-3 py-2 text-[13px] text-danger">
          <span className="font-mono">{prefs.hostname}</span> is no longer available to you, so tunnels without{" "}
          <code className="font-mono">--subdomain</code> or <code className="font-mono">--domain</code> don&apos;t start.
          Choose another address.
        </p>
      ) : null}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Address" htmlFor="pref-address">
          <Select
            id="pref-address"
            name="address"
            value={address}
            onValueChange={setAddress}
            required
            placeholder="Choose…"
            options={[
              { value: "static", label: `My default static hostname${defaultHostname ? ` (${defaultHostname})` : ""}` },
              { value: "random", label: `Random name under ${baseDomain}` },
              ...(own.length ? [{ label: "My domains", options: own.map(option) }] : []),
              ...teams.map((t) => ({ label: t, options: domains.filter((d) => d.teamName === t).map(option) })),
            ]}
          />
        </Field>
        {wildcard ? (
          <fieldset>
            <legend className="mb-1.5 text-[13px] font-medium text-ink">Name under {wildcard.slice(1)}</legend>
            <div className="flex flex-wrap items-center gap-x-5 gap-y-2 text-[13px] text-ink">
              {[
                { id: "random", label: "Random" },
                { id: "fixed", label: "Fixed" },
              ].map((n) => (
                <label key={n.id} className="flex h-9 cursor-pointer items-center gap-2">
                  <input
                    type="radio"
                    name="naming"
                    value={n.id}
                    checked={naming === n.id}
                    onChange={() => setNaming(n.id)}
                    className="accent-[var(--ink)]"
                  />
                  {n.label}
                </label>
              ))}
              {naming === "fixed" ? (
                <span className="flex min-w-0 items-center gap-1.5">
                  <input
                    name="label"
                    aria-label="Name"
                    value={label}
                    onChange={(e) => setLabel(e.target.value)}
                    placeholder="app"
                    required
                    maxLength={63}
                    autoCapitalize="none"
                    spellCheck={false}
                    className={cn(inputClass, "w-32 font-mono text-[12.5px]")}
                  />
                  <span className="truncate font-mono text-[12.5px] text-muted">{wildcard}</span>
                </span>
              ) : null}
            </div>
          </fieldset>
        ) : null}
      </div>

      <AccessFields
        idPrefix="pref"
        legend="Who can open your tunnels"
        publicHint="Unless the domain has its own setting."
        mode={mode}
        onMode={setMode}
        hasPassword={prefs.hasPassword}
        providers={providers}
        providerId={prefs.providerId}
        allow={prefs.allow}
      />

      <div className="flex flex-wrap items-center gap-3">
        <SubmitButton size="sm" pendingText="Saving…" pending={pending} disabled={mode === "oidc" && providers.length === 0}>
          Save preferences
        </SubmitButton>
        <p className="max-w-[80ch] text-[12px] text-muted">
          A domain&apos;s own access settings and a team&apos;s required sign-in come first. On the command line,{" "}
          <code className="whitespace-nowrap font-mono">--domain</code>, <code className="font-mono">--password</code>,{" "}
          <code className="font-mono">--oidc</code> and <code className="font-mono">--public</code> override this.
        </p>
      </div>
      <FormMessage state={state} />
    </form>
  );
}
