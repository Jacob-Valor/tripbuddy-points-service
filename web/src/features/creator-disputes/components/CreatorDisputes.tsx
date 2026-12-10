import { useState } from "react";
import { QueryState } from "../../../components/QueryState";
import { Input, Label, Select } from "../../../components/ui/input";
import { Skeleton } from "../../../components/ui/skeleton";
import { useCan } from "../../auth/SessionProvider";
import { type DisputeStatus, useDisputes } from "../api";
import { byNearerDue, STATUS_TONES } from "../disputes";
import { useDisputesI18n as useI18n } from "../i18n";
import { DisputeDetail } from "./DisputeDetail";
import { DisputesTable } from "./DisputesTable";
import { RecordDisputeDialog } from "./RecordDisputeDialog";

// Intent 0045 req. 15 (bp.read to see, bp.adjust to record and decide): creator statement disputes,
// a section of the lazy creators pages, so the first screen carries none of it. With userId it shows
// one creator's disputes (the creator page). A row opens its detail below the table.
export function CreatorDisputes({ userId }: { userId?: string }) {
  const { t } = useI18n();
  const mayAdjust = useCan("bp.adjust");
  const [status, setStatus] = useState<DisputeStatus | "">(userId ? "" : "open");
  const [month, setMonth] = useState("");
  const [user, setUser] = useState("");
  const [overdue, setOverdue] = useState(false);
  const [open, setOpen] = useState<string>();
  const q = useDisputes({ status: status || undefined, period_month: month, user_id: userId ?? user.trim(), overdue });
  return (
    <section className="grid gap-3" aria-label={t("disp.list")}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="m-0 text-lg font-semibold">{t("disp.list")}</h2>
        {mayAdjust && <RecordDisputeDialog userId={userId} onRecorded={setOpen} />}
      </div>
      <p className="m-0 text-sm text-muted">{t("disp.help")}</p>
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
        {!userId && (
          <Label>
            {t("disp.creator")}
            <Input className="mono" value={user} onChange={(e) => setUser(e.target.value)} />
          </Label>
        )}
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
            <DisputesTable rows={[...rows].sort(byNearerDue)} onOpen={setOpen} />
          )
        }
      </QueryState>
      {open && <DisputeDetail id={open} />}
    </section>
  );
}
