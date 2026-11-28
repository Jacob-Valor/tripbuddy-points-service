import type { CSSProperties } from "react";
import { nonProdEnv } from "../../lib/config";
import { useI18n } from "../../lib/i18n";

// The strip's height, and the one place it is written: the strip is this tall, and the pinned
// sidebar and top bar sit under it (`top-(--env-h)`, set from envOffset on the shell).
const ENV_STRIP_HEIGHT = "1.75rem";

// The `--env-h` the shell sets: the strip's height, or nothing in prod where there is no strip.
export function envOffset(): CSSProperties {
  return { "--env-h": nonProdEnv() ? ENV_STRIP_HEIGHT : "0px" } as CSSProperties;
}

// Non-prod environments are unmistakable on every screen (spec §3).
export function EnvStrip() {
  const { t } = useI18n();
  const env = nonProdEnv();
  if (!env) return null;
  const name = env.toUpperCase();
  return (
    <div
      role="note"
      style={{ height: ENV_STRIP_HEIGHT }}
      className="sticky top-0 z-40 flex items-center justify-center border-b border-line bg-raised bg-[repeating-linear-gradient(-45deg,var(--orange-bg),var(--orange-bg)_10px,transparent_10px,transparent_20px)] text-xs font-semibold tracking-wide text-orange"
    >
      <span className="max-[600px]:hidden">{t("env.long", { env: name })}</span>
      <span className="hidden max-[600px]:inline">{t("env.short", { env: name })}</span>
    </div>
  );
}
