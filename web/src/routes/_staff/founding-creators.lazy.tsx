import { createLazyFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../components/PageHeader";
import { QueryState } from "../../components/QueryState";
import { Skeleton } from "../../components/ui/skeleton";
import { useCreators } from "../../features/creators/api";
import { FoundingCreators } from "../../features/creators/components/FoundingCreators";
import { useCreatorsI18n as useI18n } from "../../features/creators/i18n";
import { useGuaranteeSummary } from "../../features/guarantee/api";
import { errorText } from "../../lib/api/errors";
import { config } from "../../lib/config";

export const Route = createLazyFileRoute("/_staff/founding-creators")({ component: FoundingCreatorsPage });

// Intent 0044: today's Founding Creators from intent 0041's list (invites live in identity), with
// the guarantee's columns and lifetime totals (req. 3).
function FoundingCreatorsPage() {
  const { t } = useI18n();
  const list = useCreators({ basis: "founding" });
  const guarantee = useGuaranteeSummary();
  return (
    <>
      <PageHeader title={t("nav.foundingCreators")} subtitle={t("founding.help")} />
      {guarantee.isError && (
        <p role="alert" className="text-sm text-red">
          {errorText(guarantee.error, t)}
        </p>
      )}
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => <FoundingCreators rows={rows} inviteUrl={config().identity_invite_url} guarantee={guarantee.data} />}
      </QueryState>
    </>
  );
}
