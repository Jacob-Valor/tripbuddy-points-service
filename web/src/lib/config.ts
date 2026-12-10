// Runtime settings from cmd/dashboard's /config.json, so one build runs in every environment.
type Environment = "dev" | "uat" | "prod";
// identity_invite_url: identity's Founding Creator invite page (intent 0044), "" while identity has none.
export type RuntimeConfig = { backend_url: string; environment: Environment; runbook_url: string; identity_invite_url: string };

let current: RuntimeConfig | null = null;

export async function loadConfig(): Promise<RuntimeConfig> {
  const res = await fetch("/config.json", { cache: "no-store" });
  if (!res.ok) throw new Error(`config.json: ${res.status}`);
  current = (await res.json()) as RuntimeConfig;
  return current;
}

export function config(): RuntimeConfig {
  if (!current) throw new Error("config not loaded");
  return current;
}

// The environment to name on every screen (a strip, a sidebar tag), or null in prod where the screens stay plain.
export function nonProdEnv(): Exclude<Environment, "prod"> | null {
  const env = config().environment;
  return env === "prod" ? null : env;
}
