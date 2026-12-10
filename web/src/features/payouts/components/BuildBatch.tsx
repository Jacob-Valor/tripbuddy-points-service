import { useState } from "react";
import { toast } from "sonner";
import { Button } from "../../../components/ui/button";
import { Card, CardTitle } from "../../../components/ui/card";
import { Input, Label } from "../../../components/ui/input";
import { Segmented } from "../../../components/ui/segmented";
import { errorText } from "../../../lib/api/errors";
import { payoutBatchKindValues } from "../../../lib/api/generated/admin";
import { formatLAK } from "../../../lib/money";
import { useSettings } from "../../auth/me";
import { MONTH, previousLaoMonth } from "../../statements/addsUp";
import { useBuild, useCandidates } from "../api";
import { usePayoutsI18n as useI18n } from "../i18n";
import { type BatchKind, leftOutByReason } from "../payouts";
import { LineTable } from "./LineTable";

// Screen 1 (spec Design): what a build of month and kind would write now, who is left out and why,
// the open disputes as a warning; then Build. The server decides everything again under its locks.
export function BuildBatch({ onBuilt }: { onBuilt: (id: string) => void }) {
  const { t } = useI18n();
  const settings = useSettings();
  const [month, setMonth] = useState(previousLaoMonth(new Date()));
  const [kind, setKind] = useState<BatchKind>("monthly");
  const [shown, setShown] = useState<string>();
  const candidates = useCandidates(shown, kind);
  const build = useBuild();
  const c = candidates.data;
  return (
    <Card className="grid gap-4">
      <CardTitle>{t("pay.build.title")}</CardTitle>
      <p className="m-0 text-sm text-muted">{t("pay.build.help", { day: settings?.payout_build_day ?? 21 })}</p>
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (MONTH.test(month)) setShown(month);
        }}
      >
        <Label>
          {t("pay.month")}
          <Input type="month" value={month} onChange={(e) => setMonth(e.target.value)} />
        </Label>
        <Segmented
          label={t("pay.kind")}
          value={kind}
          options={payoutBatchKindValues.map((k) => ({ value: k, label: t(`pay.kind.${k}`) }))}
          onChange={setKind}
        />
        <Button type="submit">{t("pay.build.preview")}</Button>
      </form>
      {candidates.isError && (
        <p role="alert" className="text-sm text-red">
          {errorText(candidates.error, t)}
        </p>
      )}
      {c && (
        <>
          {c.open_disputes > 0 && (
            <p role="status" className="m-0 text-sm text-orange">
              {t("pay.build.disputes", { n: c.open_disputes })}
            </p>
          )}
          <h3 className="m-0 text-base font-semibold">
            {t("pay.payable")} · {c.line_count} · <span className="num">{formatLAK(c.total_lak)}</span>
          </h3>
          <LineTable lines={c.lines} />
          <h3 className="m-0 text-base font-semibold">{t("pay.leftOut")}</h3>
          <ul className="m-0 grid list-none gap-2 p-0 text-sm">
            {leftOutByReason(c.left_out).map(([reason, rows]) => (
              <li key={reason}>
                <span className="font-semibold">{t(`pay.reason.${reason}`)}</span> ({rows.length}):{" "}
                {rows.map((r) => (
                  <span key={r.user_id} className="mr-3 whitespace-nowrap">
                    <code>{r.user_id}</code> <span className="num">{formatLAK(r.owed_lak)}</span>
                  </span>
                ))}
              </li>
            ))}
          </ul>
          <div>
            <Button
              variant="primary"
              disabled={build.isPending || c.line_count === 0}
              onClick={async () => {
                try {
                  const b = await build.mutateAsync({ month: c.period_month, kind: c.kind });
                  toast.success(t("pay.build.done"));
                  onBuilt(b.id);
                } catch (e) {
                  toast.error(errorText(e, t));
                }
              }}
            >
              {t("pay.build.submit")}
            </Button>
          </div>
        </>
      )}
    </Card>
  );
}
