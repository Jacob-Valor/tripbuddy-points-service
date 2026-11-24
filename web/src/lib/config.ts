// Runtime settings from cmd/dashboard's /config.json, so one build runs in every environment.
export type RuntimeConfig = { backend_url: string; admin_api_base: string; environment: "dev" | "uat" | "prod" };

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
