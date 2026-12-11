import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { PageHeader } from "../../components/PageHeader";
import { QueryState } from "../../components/QueryState";
import { Button } from "../../components/ui/button";
import { Input, Label } from "../../components/ui/input";
import { Skeleton } from "../../components/ui/skeleton";
import { useGuaranteeMonth } from "../../features/guarantee/api";
import { MonthView } from "../../features/guarantee/components/MonthView";
import { useGuaranteeI18n as useI18n } from "../../features/guarantee/i18n";
import { MONTH, previousLaoMonth } from "../../features/statements/addsUp";

export const Route = createLazyFileRoute("/_staff/guarantee")({ component: GuaranteePage });

// Intent 0044 req. 12: one month of guarantee lines at a time, Approve and Exclude on pending ones.
function GuaranteePage() {
  const { t } = useI18n();
  const month = Route.useSearch().month ?? previousLaoMonth(new Date());
  const navigate = useNavigate({ from: "/guarantee" });
  const [typed, setTyped] = useState(month);
  const view = useGuaranteeMonth(month);
  return (
    <>
      <PageHeader title={t("nav.guarantee")} subtitle={t("gua.help")} />
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (MONTH.test(typed)) navigate({ search: { month: typed } });
        }}
      >
        <Label>
          {t("gua.month")}
          <Input type="month" value={typed} onChange={(e) => setTyped(e.target.value)} />
        </Label>
        <Button type="submit">{t("gua.show")}</Button>
      </form>
      <QueryState query={view} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(m) => (m ? <MonthView m={m} /> : <p className="text-muted">{t("gua.notComputed", { month })}</p>)}
      </QueryState>
    </>
  );
}
