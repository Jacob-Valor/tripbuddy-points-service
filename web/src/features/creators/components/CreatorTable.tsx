import { Link } from "@tanstack/react-router";
import { createColumnHelper, type DisplayColumnDef } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import type { Creator, CreatorTarget } from "../api";
import { BASIS_TONES, foundingWindow, targetNumbers } from "../creators";
import { useCreatorsI18n as useI18n } from "../i18n";

const col = createColumnHelper<typeof features, Creator>();

export function BasisPill({ today }: { today: Creator["today"] }) {
  const { t } = useI18n();
  return (
    <Pill tone={BASIS_TONES[today.basis]} title={today.reason === "not_creator" ? t("creators.notCreator") : undefined}>
      {t(`creators.basis.${today.basis}`)}
    </Pill>
  );
}

export function PayoutPill({ ready }: { ready: boolean }) {
  const { t } = useI18n();
  return <Pill tone={ready ? "ok" : "warn"}>{t(ready ? "creators.payout.true" : "creators.payout.false")}</Pill>;
}

// "followers 240 / 100, views 3,150 / 1,500 · met", or "Never checked".
export function TargetLine({ target }: { target?: CreatorTarget | null }) {
  const { t } = useI18n();
  if (!target) return <span className="text-muted">{t("creators.neverChecked")}</span>;
  return (
    <span>
      <span className="mono">{target.month}</span> ·{" "}
      <span className="num">{t("creators.targetLine", targetNumbers(target))}</span> ·{" "}
      <Pill tone={target.met ? "ok" : "neutral"}>{t(target.met ? "creators.met" : "creators.notMet")}</Pill>
    </span>
  );
}

// A column another page adds after 0041's (the guarantee's on Founding Creators).
export type CreatorColumn = DisplayColumnDef<typeof features, Creator, unknown>;

export function CreatorTable({ rows, extra = [] }: { rows: Creator[]; extra?: CreatorColumn[] }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("user_id", {
      header: t("creators.userId"),
      cell: (c) => (
        <Link
          to="/creators/$userId"
          params={{ userId: c.getValue() }}
          className="mono inline-flex min-h-6 items-center font-semibold whitespace-nowrap hover:underline"
        >
          {c.getValue()}
        </Link>
      ),
    }),
    col.accessor("today", { header: t("creators.today"), cell: (c) => <BasisPill today={c.getValue()} /> }),
    col.accessor("payout_ready", { header: t("creators.payoutReady"), cell: (c) => <PayoutPill ready={c.getValue()} /> }),
    col.display({
      id: "founding",
      header: t("creators.founding"),
      cell: (c) => foundingWindow(c.row.original.founding_from, c.row.original.founding_until) ?? "—",
    }),
    col.accessor("target", { header: t("creators.target"), cell: (c) => <TargetLine target={c.getValue()} /> }),
    col.accessor("updated_at", { header: t("creators.updated"), cell: (c) => formatVientiane(c.getValue()) }),
  ];
  return <DataTable label={t("nav.creators")} columns={[...columns, ...extra]} data={rows} rowId={(c) => c.user_id} />;
}
