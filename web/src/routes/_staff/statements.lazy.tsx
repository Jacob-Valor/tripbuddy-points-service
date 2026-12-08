import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { PageHeader } from "../../components/PageHeader";
import { QueryState } from "../../components/QueryState";
import { Button } from "../../components/ui/button";
import { Input, Label } from "../../components/ui/input";
import { Skeleton } from "../../components/ui/skeleton";
import { SPONSOR_ID, sponsorId } from "../../features/accounts/accounts";
import { useAccounts } from "../../features/accounts/api";
import { useCan } from "../../features/auth/SessionProvider";
import { useFundsI18n as useI18n } from "../../features/funds/i18n";
import { MONTH, previousLaoMonth } from "../../features/statements/addsUp";
import { useStatement } from "../../features/statements/api";
import { StatementCard } from "../../features/statements/components/StatementCard";

export const Route = createLazyFileRoute("/_staff/statements")({ component: Statements });

// The server's codes (MONTH_NOT_FINISHED, VALIDATION_ERROR) are shown as QueryState shows any
// refusal: "CODE: message".
function Statements() {
  const { t } = useI18n();
  const search = Route.useSearch();
  const navigate = useNavigate({ from: "/statements" });
  const [sponsor, setSponsor] = useState(search.sponsor ?? "");
  const [month, setMonth] = useState(search.month ?? previousLaoMonth(new Date()));
  const [invalid, setInvalid] = useState(false);
  // Only bp.read lists accounts; a bp.report-only person types the sponsor id.
  const accounts = useAccounts({ enabled: useCan("bp.read") });
  const sponsors = (accounts.data ?? []).map((a) => sponsorId(a.id)).filter((s): s is string => s !== null);
  const statement = useStatement(search.sponsor, search.month);
  return (
    <>
      <PageHeader title={t("nav.statements")} subtitle={t("statements.help")} />
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          const ok = SPONSOR_ID.test(sponsor.trim()) && MONTH.test(month);
          setInvalid(!ok);
          if (ok) navigate({ search: { sponsor: sponsor.trim(), month } });
        }}
      >
        <Label>
          {t("statements.sponsor")}
          <Input className="mono" list="statement-sponsors" value={sponsor} onChange={(e) => setSponsor(e.target.value)} />
          <datalist id="statement-sponsors">
            {sponsors.map((s) => (
              <option key={s} value={s} />
            ))}
          </datalist>
        </Label>
        <Label>
          {t("statements.month")}
          <Input type="month" value={month} onChange={(e) => setMonth(e.target.value)} />
        </Label>
        <Button type="submit" variant="primary" size="lg">
          {t("statements.show")}
        </Button>
      </form>
      {invalid && <p className="m-0 text-sm text-red">{t("statements.invalid")}</p>}
      {search.sponsor && search.month && (
        <QueryState query={statement} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
          {(s) => <StatementCard s={s} />}
        </QueryState>
      )}
    </>
  );
}
