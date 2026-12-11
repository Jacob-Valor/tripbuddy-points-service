import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import type { Reward } from "../api";
import { useVoucherI18n as useI18n } from "../i18n";
import { rewardHidden } from "../rewards";
import { VendorLink } from "./Links";

const col = createColumnHelper<typeof features, Reward>();

export function RewardTable({ rows }: { rows: Reward[] }) {
  const { t } = useI18n();
  const now = new Date();
  const columns = [
    col.accessor("reward_id", { header: t("vch.reward"), cell: (c) => <span className="mono">{c.getValue()}</span> }),
    col.accessor("vendor_id", { header: t("vch.vendor"), cell: (c) => <VendorLink id={c.getValue()} /> }),
    col.accessor("cost_points", {
      header: t("vch.cost"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue()} />,
    }),
    col.accessor("face_value_lak", {
      header: t("vch.face"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{formatLAK(c.getValue())}</span>,
    }),
    col.accessor("min_bill_lak", {
      header: t("vch.minBill"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{formatLAK(c.getValue())}</span>,
    }),
    col.accessor("funded_by", { header: t("vch.fundedBy"), cell: (c) => <span className="text-ink-2">{c.getValue()}</span> }),
    col.accessor("stock_limit", {
      header: t("vch.rewards.stock"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue() ?? t("vch.rewards.unlimited")}</span>,
    }),
    col.accessor("min_age", {
      header: t("vch.rewards.minAge"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue()}</span>,
    }),
    col.accessor("hidden_from", {
      header: t("vch.rewards.hiddenFrom"),
      cell: (c) => {
        const v = c.getValue();
        if (!v) return "—";
        return <Pill tone={rewardHidden(c.row.original, now) ? "warn" : "neutral"}>{formatVientiane(v)}</Pill>;
      },
    }),
    col.accessor("version", {
      header: t("vch.rewards.version"),
      meta: { align: "right" },
      cell: (c) => <span className="num text-ink-2">{c.getValue()}</span>,
    }),
  ];
  return <DataTable label={t("nav.rewards")} columns={columns} data={rows} rowId={(r) => r.reward_id} />;
}
