import { Link } from "@tanstack/react-router";
import { Wallet } from "lucide-react";
import type { ReactNode } from "react";
import { buttonClass } from "../../../components/ui/button";
import { Card, CardTitle } from "../../../components/ui/card";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import { formatPoints } from "../../../lib/money";
import type { UserStatus } from "../api";
import { type UserStatusKey, useUserStatusI18n } from "../i18n";
import { blocks, daysUntil, STOPS } from "../status";

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card className="grid content-start gap-3">
      <CardTitle className="text-base">{title}</CardTitle>
      {children}
    </Card>
  );
}

function Fields({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
      {rows.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-muted">{k}</dt>
          <dd className="m-0">{v}</dd>
        </div>
      ))}
    </dl>
  );
}

const mono = (v: ReactNode) => <span className="mono">{v}</span>;

// Read only (intent 0046): bans live in the backend; this shows what points last received.
export function UserStatusView({ s }: { s: UserStatus }) {
  const { t } = useUserStatusI18n();
  const none = <p className="m-0 text-sm text-muted">{t("userStatus.noRecord")}</p>;
  const yesNo = (b: boolean | null) => (b === null ? "—" : b ? t("userStatus.yes") : t("userStatus.no"));
  const found = blocks(s);
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="m-0 text-sm text-muted">{t("userStatus.asOf", { time: formatVientiane(s.as_of), day: s.lao_date })}</p>
        <div className="flex flex-wrap items-center gap-3">
          <Link to="/wallets/$userId" params={{ userId: s.user_id }} className={buttonClass({ size: "sm" })}>
            <Wallet aria-hidden />
            {t("userStatus.openWallet")}
          </Link>
          <span className="text-xs text-muted">{t("userStatus.vouchersLater")}</span>
        </div>
      </div>

      <Section title={t("userStatus.summary")}>
        {found.length === 0 ? (
          <p className="m-0 text-sm">{t("userStatus.nothing")}</p>
        ) : (
          <ul className="m-0 grid list-none gap-2 p-0">
            {found.map((b) => (
              <li key={b} className="flex flex-wrap items-center gap-2 text-sm">
                <Pill tone={STOPS[b] === "maybe" ? "warn" : "bad"}>{t(`userStatus.block.${b}` as UserStatusKey)}</Pill>
                <span className="text-muted">{t(`userStatus.stops.${STOPS[b]}` as UserStatusKey)}</span>
              </li>
            ))}
          </ul>
        )}
      </Section>

      <div className="grid gap-4 md:grid-cols-2">
        <Section title={t("userStatus.ban")}>
          {s.ban ? (
            <Fields
              rows={[
                [
                  t("userStatus.ban"),
                  <Pill key="b" tone={s.ban.banned ? "bad" : "ok"}>
                    {s.ban.banned ? t("userStatus.banned") : t("userStatus.notBanned")}
                  </Pill>,
                ],
                [t("userStatus.version"), mono(s.ban.version)],
                [t("userStatus.recordedAt"), formatVientiane(s.ban.recorded_at)],
              ]}
            />
          ) : (
            none
          )}
          <p className="m-0 border-t border-line pt-3 text-xs text-muted">{t("userStatus.banNote")}</p>
        </Section>

        <Section title={t("userStatus.eligibility")}>
          {s.earn_eligibility ? (
            <Fields
              rows={[
                [
                  t("userStatus.eligibility"),
                  <Pill key="e" tone={s.earn_eligibility.can_earn ? "ok" : "bad"}>
                    {s.earn_eligibility.can_earn ? t("userStatus.canEarn") : t("userStatus.cannotEarn")}
                  </Pill>,
                ],
                [t("userStatus.reason"), t(`userStatus.reason.${s.earn_eligibility.reason}` as UserStatusKey)],
                [t("userStatus.version"), mono(s.earn_eligibility.version)],
                [t("userStatus.recordedAt"), formatVientiane(s.earn_eligibility.recorded_at)],
              ]}
            />
          ) : (
            none
          )}
        </Section>

        <Section title={t("userStatus.deletion")}>
          {s.deletion ? (
            <Fields
              rows={[
                [
                  t("userStatus.deletion"),
                  <Pill key="d" tone={s.deletion.pending ? "bad" : "neutral"}>
                    {s.deletion.pending ? t("userStatus.deletionPending") : t("userStatus.deletionCancelled")}
                  </Pill>,
                ],
                ...(s.deletion.requested_at && s.deletion.forfeit_due_at
                  ? ([
                      [t("userStatus.requestedAt"), formatVientiane(s.deletion.requested_at)],
                      [
                        t("userStatus.forfeitDue"),
                        `${formatVientiane(s.deletion.forfeit_due_at)} · ${t("userStatus.forfeitIn", {
                          days: daysUntil(s.deletion.forfeit_due_at, s.as_of),
                          grace: s.deletion.grace_days,
                        })}`,
                      ],
                    ] as [string, ReactNode][])
                  : []),
                [t("userStatus.version"), mono(s.deletion.version)],
                [t("userStatus.recordedAt"), formatVientiane(s.deletion.recorded_at)],
              ]}
            />
          ) : (
            none
          )}
        </Section>

        <Section title={t("userStatus.age")}>
          {s.age ? (
            s.age.known ? (
              <Fields
                rows={[
                  [t("userStatus.is13"), yesNo(s.age.is_13_plus)],
                  [t("userStatus.is18"), yesNo(s.age.is_18_plus)],
                  [t("userStatus.turns13"), mono(s.age.turns_13_on)],
                  [t("userStatus.turns18"), mono(s.age.turns_18_on)],
                  [t("userStatus.version"), mono(s.age.version)],
                  [t("userStatus.recordedAt"), formatVientiane(s.age.recorded_at)],
                ]}
              />
            ) : (
              <p className="m-0 text-sm">{t("userStatus.ageUnknown")}</p>
            )
          ) : (
            none
          )}
        </Section>

        <Section title={t("userStatus.testGroup")}>
          {s.test_group ? (
            <Fields
              rows={[
                [
                  t("userStatus.testGroup"),
                  <Pill key="t" tone={s.test_group.withheld_now ? "warn" : "neutral"}>
                    {s.test_group.in_test ? t("userStatus.inTest") : t("userStatus.inControl")}
                  </Pill>,
                ],
                [
                  t("userStatus.run"),
                  `#${s.test_group.run_id} · ${s.test_group.run_running ? t("userStatus.runRunning") : t("userStatus.runEnded")}`,
                ],
                [t("userStatus.assignedAt"), formatVientiane(s.test_group.assigned_at)],
                ...(s.test_group.withheld_until
                  ? ([[t("userStatus.withheldUntil"), formatVientiane(s.test_group.withheld_until)]] as [string, ReactNode][])
                  : []),
                [t("userStatus.withheldNow"), yesNo(s.test_group.withheld_now)],
              ]}
            />
          ) : (
            none
          )}
        </Section>

        <Section title={t("userStatus.wallet")}>
          {s.wallet ? (
            <Fields
              rows={[
                [t("userStatus.balance"), mono(formatPoints(s.wallet.balance))],
                [t("userStatus.locked"), mono(formatPoints(s.wallet.locked))],
                [t("userStatus.spendable"), mono(formatPoints(s.wallet.spendable))],
              ]}
            />
          ) : (
            none
          )}
        </Section>
      </div>
    </div>
  );
}
