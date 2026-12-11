import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { formatLAK } from "../../../lib/money";
import { useSettings } from "../../auth/me";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import { sortAccounts } from "../accounts";
import type { Account } from "../api";

const col = createColumnHelper<typeof features, Account>();

export function AccountTable({ rows }: { rows: Account[] }) {
  const { t } = useI18n();
  const settings = useSettings();
  const columns = [
    col.accessor("id", {
      header: t("issues.account"),
      cell: (c) => (
        <Link
          to="/accounts/$accountId"
          params={{ accountId: c.getValue() }}
          className="mono inline-flex min-h-6 items-center font-semibold whitespace-nowrap hover:underline"
        >
          {c.getValue()}
        </Link>
      ),
    }),
    col.accessor("kind", { header: t("issues.kindLabel"), cell: (c) => t(`accounts.kind.${c.getValue()}`) }),
    col.accessor("balance", {
      header: t("accounts.balance"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue()} />,
    }),
    col.display({
      id: "lak",
      header: t("accounts.lakValue"),
      meta: { align: "right" },
      cell: (c) =>
        c.row.original.kind === "sponsor" && settings ? (
          <span className="num text-ink-2">{formatLAK(c.row.original.balance * settings.sponsor_point_lak)}</span>
        ) : (
          "—"
        ),
    }),
  ];
  return <DataTable label={t("nav.accounts")} columns={columns} data={sortAccounts(rows)} rowId={(a) => a.id} />;
}
