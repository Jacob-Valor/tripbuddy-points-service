import { createLazyFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../components/PageHeader";
import { QueryState } from "../../components/QueryState";
import { Skeleton } from "../../components/ui/skeleton";
import { useCreators } from "../../features/creators/api";
import { FoundingCreators } from "../../features/creators/components/FoundingCreators";
import { useCreatorsI18n as useI18n } from "../../features/creators/i18n";
import { config } from "../../lib/config";

export const Route = createLazyFileRoute("/_staff/founding-creators")({ component: FoundingCreatorsPage });

// Intent 0044 part 1: today's Founding Creators from intent 0041's list; invites live in identity.
function FoundingCreatorsPage() {
  const { t } = useI18n();
  const list = useCreators({ basis: "founding" });
  return (
    <>
      <PageHeader title={t("nav.foundingCreators")} subtitle={t("founding.help")} />
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => <FoundingCreators rows={rows} inviteUrl={config().identity_invite_url} />}
      </QueryState>
    </>
  );
}
