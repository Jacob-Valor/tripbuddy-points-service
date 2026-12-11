import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import type { Issue } from "../api";
import { IssueStatusBadge, KindBadge } from "./KindBadge";

const col = createColumnHelper<typeof features, Issue>();

export function AccountLink({ id }: { id: string }) {
  return (
    <Link
      to="/accounts/$accountId"
      params={{ accountId: id }}
      className="mono inline-flex min-h-6 items-center whitespace-nowrap text-ink-2 hover:text-ink hover:underline"
    >
      {id}
    </Link>
  );
}

export function IssueTable({ rows }: { rows: Issue[] }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("created_at", {
      header: t("adj.requestedAt"),
      cell: (c) => (
        <Link
          to="/issues/$issueId"
          params={{ issueId: c.row.original.id }}
          className="inline-flex min-h-6 items-center font-semibold whitespace-nowrap hover:underline"
        >
          {formatVientiane(c.getValue())}
        </Link>
      ),
    }),
    col.accessor("kind", { header: t("issues.kindLabel"), cell: (c) => <KindBadge kind={c.getValue()} /> }),
    col.accessor("account_id", {
      header: t("issues.account"),
      cell: (c) => (
        <span className="inline-flex flex-wrap items-center gap-1">
          {c.row.original.from_account && (
            <>
              <AccountLink id={c.row.original.from_account} /> →
            </>
          )}
          <AccountLink id={c.getValue()} />
        </span>
      ),
    }),
    col.accessor("amount", {
      header: t("common.points"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue()} signed />,
    }),
    col.accessor("lak_paid", {
      header: "LAK",
      meta: { align: "right" },
      cell: (c) => <span className="num text-ink-2">{c.getValue() ? formatLAK(c.getValue()) : "—"}</span>,
    }),
    col.accessor("requested_by", {
      header: t("adj.requestedBy"),
      cell: (c) => <span className="text-ink-2">{c.getValue()}</span>,
    }),
    col.accessor("status", { header: t("ks.state"), cell: (c) => <IssueStatusBadge status={c.getValue()} /> }),
  ];
  return <DataTable label={t("nav.issues")} columns={columns} data={rows} rowId={(i) => i.id} />;
}
