import { createLazyFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Input, Label, Select } from "../../../components/ui/input";
import { Skeleton } from "../../../components/ui/skeleton";
import { useCan } from "../../../features/auth/SessionProvider";
import { type DisputeStatus, useDisputes } from "../../../features/creator-disputes/api";
import { DisputesTable } from "../../../features/creator-disputes/components/DisputesTable";
import { RecordDisputeDialog } from "../../../features/creator-disputes/components/RecordDisputeDialog";
import { byNearerDue, STATUS_TONES } from "../../../features/creator-disputes/disputes";
import { useDisputesI18n as useI18n } from "../../../features/creator-disputes/i18n";

export const Route = createLazyFileRoute("/_staff/creator-disputes/")({ component: CreatorDisputes });

// Intent 0045 req. 15 (bp.read to see, bp.adjust to record): every dispute, the nearer due first.
function CreatorDisputes() {
  const { t } = useI18n();
  const mayAdjust = useCan("bp.adjust");
  const [status, setStatus] = useState<DisputeStatus | "">("open");
  const [month, setMonth] = useState("");
  const [userId, setUserId] = useState("");
  const [overdue, setOverdue] = useState(false);
  const q = useDisputes({ status: status || undefined, period_month: month, user_id: userId.trim(), overdue });
  return (
    <>
      <PageHeader
        title={t("nav.creatorDisputes")}
        subtitle={t("disp.help")}
        actions={mayAdjust ? <RecordDisputeDialog /> : null}
      />
      <div className="flex flex-wrap items-end gap-3">
        <Label>
          {t("disp.status")}
          <Select value={status} onChange={(e) => setStatus(e.target.value as DisputeStatus | "")}>
            <option value="">{t("disp.all")}</option>
            {(Object.keys(STATUS_TONES) as DisputeStatus[]).map((s) => (
              <option key={s} value={s}>
                {t(`disp.status.${s}`)}
              </option>
            ))}
          </Select>
        </Label>
        <Label>
          {t("disp.month")}
          <Input type="month" value={month} onChange={(e) => setMonth(e.target.value)} />
        </Label>
        <Label>
          {t("disp.creator")}
          <Input className="mono" value={userId} onChange={(e) => setUserId(e.target.value)} />
        </Label>
        <label className="flex min-h-10 items-center gap-2 text-sm">
          <input type="checkbox" checked={overdue} onChange={(e) => setOverdue(e.target.checked)} />
          {t("disp.overdueOnly")}
        </label>
      </div>
      <QueryState query={q} skeleton={<Skeleton className="h-48 w-full rounded-card" />}>
        {(rows) =>
          rows.length === 0 ? (
            <p className="m-0 text-sm text-muted">{t("disp.none")}</p>
          ) : (
            <DisputesTable rows={[...rows].sort(byNearerDue)} />
          )
        }
      </QueryState>
    </>
  );
}
