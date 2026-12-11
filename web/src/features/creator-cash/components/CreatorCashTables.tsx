import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK, formatPoints } from "../../../lib/money";
import type { CreatorCashClose, CreatorCashDay, CreatorCashHold, CreatorCashLine } from "../api";
import { factorPercent, OUTCOME_TONES } from "../creatorCash";
import { useCreatorCashI18n as useI18n } from "../i18n";
import { HoldActions } from "./HoldActions";

const closeCol = createColumnHelper<typeof features, CreatorCashClose>();
const lineCol = createColumnHelper<typeof features, CreatorCashLine>();
const holdCol = createColumnHelper<typeof features, CreatorCashHold>();
const dayCol = createColumnHelper<typeof features, CreatorCashDay>();

const lak = (n: number) => <span className="num">{formatLAK(n)}</span>;

export function CreatorLink({ userId }: { userId: string }) {
  return (
    <Link
      to="/creators/$userId"
      params={{ userId }}
      className="mono inline-flex min-h-6 items-center font-semibold hover:underline"
    >
      {userId}
    </Link>
  );
}

// The month button opens that close's lines below the table (CreatorCashCloses).
export function ClosesTable({ rows, onOpen }: { rows: CreatorCashClose[]; onOpen: (month: string) => void }) {
  const { t } = useI18n();
  const columns = [
    closeCol.accessor("month", {
      header: t("cash.month"),
      cell: (c) => (
        <button
          type="button"
          onClick={() => onOpen(c.getValue())}
          className="mono inline-flex min-h-6 cursor-pointer items-center font-semibold hover:underline"
        >
          {c.getValue()}
        </button>
      ),
    }),
    closeCol.accessor("budget_lak", { header: t("cash.budget"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    closeCol.display({
      id: "factor",
      header: t("cash.factor"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{factorPercent(c.row.original.factor_num, c.row.original.factor_den)}</span>,
    }),
    closeCol.accessor("full_lak", { header: t("cash.full"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    closeCol.accessor("held_lak", { header: t("cash.held"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    closeCol.accessor("final_lak", { header: t("cash.final"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    closeCol.accessor("finished_at", { header: t("cash.finished"), cell: (c) => formatVientiane(c.getValue()) }),
  ];
  return <DataTable label={t("cash.closes")} columns={columns} data={rows} rowId={(c) => c.month} />;
}

export function LinesTable({ rows }: { rows: CreatorCashLine[] }) {
  const { t } = useI18n();
  const columns = [
    lineCol.accessor("user_id", { header: t("cash.lines"), cell: (c) => <CreatorLink userId={c.getValue()} /> }),
    lineCol.accessor("estimate_lak", { header: t("cash.estimate"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    lineCol.accessor("full_lak", { header: t("cash.full"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    lineCol.accessor("capped_lak", { header: t("cash.capped"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    lineCol.accessor("cut_lak", { header: t("cash.cut"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    lineCol.accessor("held_lak", { header: t("cash.held"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    lineCol.accessor("final_lak", { header: t("cash.final"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    lineCol.accessor("month_close_lak", {
      header: t("cash.monthClose"),
      meta: { align: "right" },
      cell: (c) => lak(c.getValue()),
    }),
  ];
  return <DataTable label={t("cash.lines")} columns={columns} data={rows} rowId={(l) => l.user_id} />;
}

export function HoldsTable({ rows, withUser = true }: { rows: CreatorCashHold[]; withUser?: boolean }) {
  const { t } = useI18n();
  const columns = [
    holdCol.accessor("month", { header: t("cash.month"), cell: (c) => <span className="mono">{c.getValue()}</span> }),
    ...(withUser
      ? [holdCol.accessor("user_id", { header: t("cash.lines"), cell: (c) => <CreatorLink userId={c.getValue()} /> })]
      : []),
    holdCol.accessor("amount_lak", { header: t("cash.held"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    holdCol.accessor("state", {
      header: t("cash.outcome"),
      cell: (c) => <Pill tone={c.getValue() === "decided" ? "neutral" : "warn"}>{t(`cash.state.${c.getValue()}`)}</Pill>,
    }),
    holdCol.accessor("created_at", { header: t("cash.finished"), cell: (c) => formatVientiane(c.getValue()) }),
    holdCol.display({ id: "request", header: t("cash.request"), cell: (c) => <HoldActions h={c.row.original} /> }),
  ];
  return <DataTable label={t("cash.holds")} columns={columns} data={rows} rowId={(h) => String(h.id)} />;
}

export function DaysTable({ rows }: { rows: CreatorCashDay[] }) {
  const { t } = useI18n();
  const columns = [
    dayCol.accessor("earn_day", { header: t("cash.day"), cell: (c) => <span className="mono">{c.getValue()}</span> }),
    dayCol.accessor("post_id", { header: t("cash.post"), cell: (c) => <span className="mono text-xs">{c.getValue()}</span> }),
    dayCol.accessor("metric", { header: t("cash.quantity"), cell: (c) => t(`cash.metric.${c.getValue()}`) }),
    dayCol.accessor("quantity", {
      header: t("cash.quantity"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{formatPoints(c.getValue())}</span>,
    }),
    dayCol.accessor("revision", {
      header: t("cash.revision"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue()}</span>,
    }),
    dayCol.accessor("outcome", {
      header: t("cash.outcome"),
      cell: (c) => <Pill tone={OUTCOME_TONES[c.getValue()]}>{t(`cash.outcome.${c.getValue()}`)}</Pill>,
    }),
    dayCol.accessor("amount_lak", { header: t("cash.amount"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
  ];
  return (
    <DataTable label={t("cash.days")} columns={columns} data={rows} rowId={(d) => `${d.post_id}:${d.earn_day}:${d.metric}`} />
  );
}
