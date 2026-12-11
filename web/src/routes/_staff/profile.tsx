import { createFileRoute } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { PageHeader } from "../../components/PageHeader";
import { QueryState } from "../../components/QueryState";
import { LangChoice, ThemeChoice } from "../../components/shell/Preferences";
import { Card, CardTitle } from "../../components/ui/card";
import { Skeleton } from "../../components/ui/skeleton";
import { useMe } from "../../features/auth/me";
import type { Permission } from "../../features/auth/session";
import { groupPermissions, minutesLeft } from "../../features/profile/profile";
import { type I18nKey, useI18n } from "../../lib/i18n";

export const Route = createFileRoute("/_staff/profile")({ component: Profile });

// Plain words for each permission of the contract: a permission it adds fails to compile here.
const PERM_TEXT: Record<Permission, I18nKey> = {
  "bp.read": "perm.bp.read",
  "bp.adjust": "perm.bp.adjust",
  "bp.approve": "perm.bp.approve",
  "bp.kill_switch": "perm.bp.kill_switch",
  "bp.report": "perm.bp.report",
  "bp.payout": "perm.bp.payout",
  "bp.ban": "perm.bp.ban",
};

// Spec §12: who you are, what the server lets you do, how long this sign-in lasts, and your
// preferences. Name and email live in the TripBuddy account, not here.
function Profile() {
  const { t } = useI18n();
  const me = useMe();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 30_000);
    return () => clearInterval(id);
  }, []);
  return (
    <>
      <PageHeader title={t("nav.profile")} subtitle={t("profile.subtitle")} />
      <QueryState query={me} skeleton={<Skeleton className="h-64 w-full rounded-card" />}>
        {(m) => (
          <div className="grid items-start gap-4 lg:grid-cols-2">
            <Card className="flex items-center gap-4">
              <span
                aria-hidden
                className="grid size-14 shrink-0 place-items-center rounded-pill border border-line bg-raised text-2xl font-bold"
              >
                {m.subject.slice(0, 1).toUpperCase()}
              </span>
              <div className="grid min-w-0 gap-0.5">
                <b className="truncate text-xl">{m.subject}</b>
                <span className="text-sm text-muted">{t("profile.expires", { n: minutesLeft(m.expires_at, now) })}</span>
              </div>
            </Card>
            <Card className="grid gap-4">
              <CardTitle>{t("profile.prefs")}</CardTitle>
              <div className="grid gap-1.5">
                <span className="text-sm font-semibold">{t("theme.label")}</span>
                <ThemeChoice />
              </div>
              <div className="grid gap-1.5">
                <span className="text-sm font-semibold">{t("shell.language")}</span>
                <LangChoice />
              </div>
            </Card>
            <Card className="grid gap-4 lg:col-span-2">
              <CardTitle>{t("profile.access")}</CardTitle>
              {groupPermissions(m.permissions).map((g) => (
                <div key={g.prefix} className="grid gap-2">
                  <span className="mono text-xs font-semibold tracking-wider text-muted uppercase">{g.prefix}</span>
                  <ul className="m-0 grid list-none gap-2 p-0 sm:grid-cols-2">
                    {g.items.map((p) => {
                      const words = PERM_TEXT[p as Permission];
                      return (
                        <li key={p} className="grid gap-0.5 rounded-control border border-line bg-raised px-3 py-2">
                          <span className="mono font-semibold">{p}</span>
                          {words && <span className="text-sm text-ink-2">{t(words)}</span>}
                        </li>
                      );
                    })}
                  </ul>
                </div>
              ))}
            </Card>
          </div>
        )}
      </QueryState>
    </>
  );
}
