import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { ChevronLeft } from "lucide-react";
import { DataTable, type features } from "../../../components/DataTable";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import { useRewards, useVendorStaff, type VendorStaff } from "../../../features/vouchers/api";
import { RewardTable } from "../../../features/vouchers/components/RewardTable";
import { useVoucherI18n as useI18n } from "../../../features/vouchers/i18n";
import { formatVientiane } from "../../../lib/dates";

export const Route = createLazyFileRoute("/_staff/vendors/$vendorId_/staff")({ component: VendorPage });

const col = createColumnHelper<typeof features, VendorStaff>();

// A vendor as points sees it: its staff list (who may redeem there and may not spend there) and
// its rewards, both as the backend last sent them. /vendors/$vendorId is its payable statement.
function VendorPage() {
  const { t } = useI18n();
  const { vendorId } = Route.useParams();
  const staff = useVendorStaff(vendorId);
  const rewards = useRewards(vendorId);
  const columns = [
    col.accessor("user_id", {
      header: t("vch.owner"),
      cell: (c) => (
        <Link to="/wallets/$userId" params={{ userId: c.getValue() }} className="mono hover:underline">
          {c.getValue()}
        </Link>
      ),
    }),
    col.accessor("active", {
      header: t("ks.state"),
      cell: (c) => <Pill tone={c.getValue() ? "ok" : "neutral"}>{t(c.getValue() ? "vch.staffActive" : "vch.staffRemoved")}</Pill>,
    }),
    col.accessor("updated_at", { header: t("vch.updated"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("version", {
      header: t("vch.rewards.version"),
      meta: { align: "right" },
      cell: (c) => <span className="num text-ink-2">{c.getValue()}</span>,
    }),
  ];
  return (
    <>
      <Link to="/rewards" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.rewards")}
      </Link>
      <PageHeader title={t("vch.vendorTitle", { id: vendorId })} subtitle={t("vch.staffHelp")} />
      <Link to="/vendors/$vendorId" params={{ vendorId }} className="text-sm text-ink-2 hover:text-ink hover:underline">
        {t("vch.statementLink")}
      </Link>
      <section className="grid gap-2">
        <h2 className="m-0 text-lg font-semibold">{t("vch.staff")}</h2>
        <QueryState query={staff} skeleton={<Skeleton className="h-32 w-full rounded-card" />}>
          {(rows) =>
            rows.length === 0 ? (
              <p className="m-0 text-sm text-muted">{t("vch.noStaff")}</p>
            ) : (
              <DataTable label={t("vch.staff")} columns={columns} data={rows} rowId={(s) => `${s.vendor_id}:${s.user_id}`} />
            )
          }
        </QueryState>
      </section>
      <section className="grid gap-2">
        <h2 className="m-0 text-lg font-semibold">{t("nav.rewards")}</h2>
        <QueryState query={rewards} skeleton={<Skeleton className="h-32 w-full rounded-card" />}>
          {(page) =>
            page.rewards.length === 0 ? (
              <p className="m-0 text-sm text-muted">{t("vch.rewards.empty")}</p>
            ) : (
              <RewardTable rows={page.rewards} />
            )
          }
        </QueryState>
      </section>
    </>
  );
}
