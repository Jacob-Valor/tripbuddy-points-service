import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { RequirePermission } from "../../../components/RequirePermission";
import { Button } from "../../../components/ui/button";
import { Skeleton } from "../../../components/ui/skeleton";
import { NewAdjustmentDialog } from "../../../features/adjustments/components/NewAdjustmentDialog";
import { useWallet } from "../../../features/wallets/api";
import { EntriesTable } from "../../../features/wallets/components/EntriesTable";
import { WalletSummary } from "../../../features/wallets/components/WalletSummary";
import { useI18n } from "../../../lib/i18n";

export const Route = createFileRoute("/_staff/wallets/$userId")({ component: Wallet });

function Wallet() {
  const { t } = useI18n();
  const { userId } = Route.useParams();
  const q = useWallet(userId);
  const first = q.data?.pages[0];
  const entries = q.data?.pages.flatMap((p) => p?.entries ?? []);
  return (
    <>
      <PageHeader
        title={`${t("nav.wallets")}: ${userId}`}
        actions={
          <RequirePermission perm="bp.adjust">
            <NewAdjustmentDialog userId={userId} />
          </RequirePermission>
        }
      />
      <div className="grid gap-6">
        {first ? (
          <WalletSummary
            balance={first.balance ?? 0}
            locked={first.locked ?? 0}
            spendable={first.spendable ?? 0}
            lastActivity={first.last_activity_at}
          />
        ) : (
          <Skeleton className="h-24 w-full" />
        )}
        <EntriesTable rows={entries} loading={q.isPending} />
        {q.hasNextPage && (
          <Button variant="secondary" disabled={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>
            {t("wallet.more")}
          </Button>
        )}
      </div>
    </>
  );
}
