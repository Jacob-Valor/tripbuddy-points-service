import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import { formatPoints } from "../../../lib/money";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import { AccountLink } from "../../issues/components/IssueTable";
import type { Campaign, CampaignStatus } from "../api";

const col = createColumnHelper<typeof features, Campaign>();

export function CampaignStatusBadge({ status }: { status: CampaignStatus }) {
  const { t } = useI18n();
  return <Pill tone={status === "active" ? "ok" : "neutral"}>{t(`campaigns.status.${status}`)}</Pill>;
}

export function CampaignTable({ rows }: { rows: Campaign[] }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("activity", {
      header: t("campaigns.activity"),
      cell: (c) => (
        <Link
          to="/campaigns/$campaignId"
          params={{ campaignId: c.row.original.id }}
          className="mono inline-flex min-h-6 items-center font-semibold whitespace-nowrap hover:underline"
        >
          {c.getValue()}
        </Link>
      ),
    }),
    col.accessor("sponsor_account", { header: t("campaigns.sponsor"), cell: (c) => <AccountLink id={c.getValue()} /> }),
    col.accessor("quota_per_user_day", {
      header: t("campaigns.quota"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{formatPoints(c.getValue())}</span>,
    }),
    col.accessor("starts_at", { header: t("campaigns.starts"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("ends_at", { header: t("campaigns.ends"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("status", { header: t("ks.state"), cell: (c) => <CampaignStatusBadge status={c.getValue()} /> }),
  ];
  return <DataTable label={t("nav.campaigns")} columns={columns} data={rows} rowId={(c) => c.id} />;
}
