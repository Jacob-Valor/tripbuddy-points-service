import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { PageHeader } from "../../components/PageHeader";
import { QueryState } from "../../components/QueryState";
import { Button } from "../../components/ui/button";
import { Input, Label } from "../../components/ui/input";
import { Skeleton } from "../../components/ui/skeleton";
import { useFarming } from "../../features/farming/api";
import { FarmingTable } from "../../features/farming/components/FarmingTable";
import { isMonday, latestLaoMonday } from "../../features/farming/farming";
import { useFarmingI18n as useI18n } from "../../features/farming/i18n";

export const Route = createLazyFileRoute("/_staff/farming")({ component: Farming });

// Weekly farming report (Spec D.8, intent 0044). The server's codes (WEEK_NOT_STARTED,
// VALIDATION_ERROR) show as QueryState shows any refusal.
function Farming() {
  const { t } = useI18n();
  const search = Route.useSearch();
  const navigate = useNavigate({ from: "/farming" });
  const [week, setWeek] = useState(search.week ?? latestLaoMonday(new Date()));
  const [invalid, setInvalid] = useState(false);
  const report = useFarming(search.week);
  const help = report.data
    ? t("farming.help", {
        min: report.data.min_redemptions,
        days: report.data.window_days,
        share: report.data.min_share_percent,
      })
    : t("farming.help", { min: 4, days: 60, share: 50 });
  return (
    <>
      <PageHeader title={t("nav.farming")} subtitle={help} />
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          const ok = isMonday(week);
          setInvalid(!ok);
          if (ok) navigate({ search: { week } });
        }}
      >
        <Label>
          {t("farming.week")}
          <Input type="date" step={7} value={week} onChange={(e) => setWeek(e.target.value)} />
        </Label>
        <Button type="submit" variant="primary" size="lg">
          {t("farming.show")}
        </Button>
      </form>
      {invalid && <p className="m-0 text-sm text-red">{t("farming.invalid")}</p>}
      <QueryState query={report} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(r) => <FarmingTable report={r} />}
      </QueryState>
    </>
  );
}
