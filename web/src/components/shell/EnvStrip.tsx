import { config } from "../../lib/config";
import { useI18n } from "../../lib/i18n";

// Non-prod environments are unmistakable on every screen (spec §3).
export function EnvStrip() {
  const { t } = useI18n();
  const env = config().environment;
  if (env === "prod") return null;
  const name = env.toUpperCase();
  return (
    <div
      role="note"
      className="sticky top-0 z-40 flex h-7 items-center justify-center border-b border-line bg-raised bg-[repeating-linear-gradient(-45deg,var(--orange-bg),var(--orange-bg)_10px,transparent_10px,transparent_20px)] text-xs font-semibold tracking-wide text-orange"
    >
      <span className="max-[600px]:hidden">{t("env.long", { env: name })}</span>
      <span className="hidden max-[600px]:inline">{t("env.short", { env: name })}</span>
    </div>
  );
}
