import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Card } from "../../../components/ui/card";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import { type FarmingReport, type FarmingRow, formatShare, linkedBy } from "../farming";
import { useFarmingI18n as useI18n } from "../i18n";

const col = createColumnHelper<typeof features, FarmingRow>();

// One row per (user, vendor) the server listed (Spec D.8); the order is the server's: share, then
// redemptions. Read-only: staff add confirmed links to the vendor's staff list in the backend.
export function FarmingTable({ report }: { report: FarmingReport }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("user_id", { header: t("farming.user"), cell: (c) => <span className="mono">{c.getValue()}</span> }),
    col.accessor("vendor_id", { header: t("farming.vendor"), cell: (c) => <span className="mono">{c.getValue()}</span> }),
    col.accessor("redemptions", {
      header: t("farming.redemptions"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue()}</span>,
    }),
    col.accessor("user_redemptions", {
      header: t("farming.total"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue()}</span>,
    }),
    col.accessor("share_permille", {
      header: t("farming.share"),
      meta: { align: "right" },
      cell: (c) => <b className="num font-semibold">{formatShare(c.getValue())}</b>,
    }),
    col.accessor("on_staff_list", {
      header: t("farming.staff"),
      cell: (c) => (c.getValue() ? <Pill tone="bad">{t("farming.onStaff")}</Pill> : "—"),
    }),
    col.display({
      id: "linked",
      header: t("farming.linked"),
      cell: (c) => {
        const r = c.row.original;
        if (r.linked_total === 0) return <span className="text-muted">{t("farming.none")}</span>;
        return (
          <ul className="m-0 grid list-none gap-1 p-0">
            {r.linked_accounts.map((l) => (
              <li key={l.user_id} className="flex flex-wrap items-center gap-1.5">
                <span className="mono">{l.user_id}</span>
                {linkedBy(l).map((by) => (
                  <Pill key={by} dot={false}>
                    {t(by === "phone" ? "farming.byPhone" : "farming.byDevice")}
                  </Pill>
                ))}
                {l.vendor_staff && <Pill tone="bad">{t("farming.vendorStaff")}</Pill>}
              </li>
            ))}
            {r.linked_total > r.linked_accounts.length && (
              <li className="text-sm text-muted">{t("farming.more", { n: r.linked_total - r.linked_accounts.length })}</li>
            )}
          </ul>
        );
      },
    }),
  ];
  return (
    <Card className="grid gap-3">
      <p className="m-0 text-sm text-muted">
        {t("farming.window", { from: formatVientiane(report.from), to: formatVientiane(report.to) })}
      </p>
      {report.rows.length === 0 ? (
        <p className="m-0 text-base">{t("farming.empty")}</p>
      ) : (
        <DataTable label={t("nav.farming")} columns={columns} data={report.rows} rowId={(r) => `${r.vendor_id}:${r.user_id}`} />
      )}
      <p className="m-0 text-sm text-muted">{t("farming.linkNote")}</p>
    </Card>
  );
}
