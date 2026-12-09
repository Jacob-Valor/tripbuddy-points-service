import { createLazyFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Skeleton } from "../../../components/ui/skeleton";
import { useAccounts } from "../../../features/accounts/api";
import { AccountTable } from "../../../features/accounts/components/AccountTable";
import { useFundsI18n as useI18n } from "../../../features/funds/i18n";

export const Route = createLazyFileRoute("/_staff/accounts/")({ component: Accounts });

function Accounts() {
  const { t } = useI18n();
  const list = useAccounts();
  return (
    <>
      <PageHeader title={t("nav.accounts")} subtitle={t("accounts.help")} />
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => <AccountTable rows={rows} />}
      </QueryState>
    </>
  );
}
