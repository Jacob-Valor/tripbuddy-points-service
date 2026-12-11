import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Card } from "../../../components/ui/card";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { type Line, type Month, OUTCOME_TONES } from "../guarantee";
import { useGuaranteeI18n as useI18n } from "../i18n";
import { LineDecision } from "./LineDecision";

const col = createColumnHelper<typeof features, Line>();

export function OutcomePill({ outcome }: { outcome: Line["outcome"] | null }) {
  const { t } = useI18n();
  if (outcome === null) return <Pill>{t("gua.outcome.none")}</Pill>;
  return <Pill tone={OUTCOME_TONES[outcome]}>{t(`gua.outcome.${outcome}`)}</Pill>;
}

// Req. 12: one month's switch state, totals against the limits, and every line with its decision.
export function MonthView({ m }: { m: Month }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("user_id", {
      header: t("gua.creator"),
      cell: (c) => (
        <Link
          to="/creators/$userId"
          params={{ userId: c.getValue() }}
          className="mono font-semibold whitespace-nowrap hover:underline"
        >
          {c.getValue()}
        </Link>
      ),
    }),
    col.accessor("posts", { header: t("gua.posts"), cell: (c) => <span className="num">{c.getValue()}</span> }),
    col.accessor("earned_lak", { header: t("gua.earned"), cell: (c) => <span className="num">{formatLAK(c.getValue())}</span> }),
    col.accessor("topup_lak", {
      header: t("gua.topup"),
      cell: (c) => {
        const v = c.getValue();
        return v === null ? "—" : <span className="num">{formatLAK(v)}</span>;
      },
    }),
    col.accessor("outcome", { header: t("gua.outcome"), cell: (c) => <OutcomePill outcome={c.getValue()} /> }),
    col.display({
      id: "decided",
      header: t("gua.decided"),
      cell: (c) => {
        const l = c.row.original;
        if (!l.decided_by || !l.decided_at) return "—";
        return (
          <span className="text-sm">
            {l.decided_by} · {formatVientiane(l.decided_at)}
            {l.reason && <span className="block text-muted">{l.reason}</span>}
          </span>
        );
      },
    }),
    col.display({ id: "actions", header: "", cell: (c) => <LineDecision line={c.row.original} switchOn={m.switch_on} /> }),
  ];
  const s = m.totals;
  return (
    <>
      <Card className="grid gap-2">
        <div className="flex flex-wrap items-center gap-3">
          <Pill tone={m.switch_on ? "ok" : "warn"}>{t(m.switch_on ? "gua.switchOn" : "gua.switchOff")}</Pill>
          {!m.switch_on && (
            <span className="text-sm text-muted">
              {t("gua.switchOffHelp")}{" "}
              <Link to="/kill-switches" className="underline">
                {t("nav.killSwitches")}
              </Link>
            </span>
          )}
        </div>
        <p className="m-0 num text-sm">
          {t("gua.approvedTotal", {
            n: s.approved_count,
            max: s.max_approved_lines,
            lak: formatLAK(s.approved_lak),
            cap: formatLAK(s.month_cap_lak),
          })}
        </p>
        <p className="m-0 num text-sm">{t("gua.pendingTotal", { n: s.pending_count, lak: formatLAK(s.pending_lak) })}</p>
      </Card>
      <DataTable label={t("nav.guarantee")} columns={columns} data={m.lines} rowId={(l) => `${l.month}:${l.user_id}`} />
    </>
  );
}
