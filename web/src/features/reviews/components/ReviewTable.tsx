import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { formatVientiane } from "../../../lib/dates";
import type { Review } from "../api";
import { useReviewsI18n as useI18n } from "../i18n";
import { OverduePill, QueueBadge } from "./StatusBadge";

const col = createColumnHelper<typeof features, Review>();

// Metadata only: the points service never receives a review's text or files (only their hashes).
export function ReviewTable({
  rows,
  loading,
  onOpen,
}: {
  rows: Review[] | undefined;
  loading: boolean;
  onOpen: (id: string) => void;
}) {
  const { t } = useI18n();
  // The server sorts by due time, so the due column leads and opens the review.
  const columns = [
    col.accessor("due_at", {
      header: t("rev.dueAt"),
      cell: (c) => (
        <span className="inline-flex items-center gap-2">
          <button
            type="button"
            onClick={() => onOpen(c.row.original.review_id)}
            className="inline-flex min-h-6 items-center font-semibold whitespace-nowrap hover:underline"
          >
            {formatVientiane(c.getValue() ?? c.row.original.queued_at ?? c.row.original.written_at)}
          </button>
          {c.row.original.overdue && <OverduePill />}
        </span>
      ),
    }),
    col.accessor("queue", {
      header: t("rev.queue"),
      cell: (c) => {
        const q = c.getValue();
        return q ? <QueueBadge queue={q} /> : "—";
      },
    }),
    col.accessor("queued_at", {
      header: t("rev.queuedAt"),
      cell: (c) => (
        <span className="whitespace-nowrap text-ink-2">{formatVientiane(c.getValue() ?? c.row.original.written_at)}</span>
      ),
    }),
    col.accessor("user_id", {
      header: t("adj.user"),
      cell: (c) => (
        <Link
          to="/wallets/$userId"
          params={{ userId: c.getValue() }}
          className="mono inline-flex min-h-6 items-center whitespace-nowrap text-ink-2 hover:text-ink hover:underline"
        >
          {c.getValue()}
        </Link>
      ),
    }),
    col.accessor("flags", {
      header: t("rev.flags"),
      cell: (c) =>
        c.getValue().length === 0 ? (
          <span className="text-muted">—</span>
        ) : (
          <span className="text-sm">
            {c
              .getValue()
              .map((f) => t(`rev.flag.${f}`))
              .join(", ")}
          </span>
        ),
    }),
    col.accessor("stars", {
      header: t("rev.stars"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue()}★</span>,
    }),
    col.accessor("points", {
      header: t("common.points"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue()} />,
    }),
  ];
  return <DataTable label={t("nav.reviews")} columns={columns} data={rows} rowId={(r) => r.review_id} loading={loading} />;
}
