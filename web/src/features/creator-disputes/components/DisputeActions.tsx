import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { errorText } from "../../../lib/api/errors";
import { formatLAK } from "../../../lib/money";
import { useSettings } from "../../auth/me";
import { useCan } from "../../auth/SessionProvider";
import { type CreatorDisputeDetail, useAnswerDispute, useCashRequest, useNoChange } from "../api";
import { parseEntryId, parseLak } from "../disputes";
import { useDisputesI18n as useI18n } from "../i18n";

// Req. 15: Mark answered, No change and Propose correction, for bp.adjust on an open dispute. The
// server refuses what the screen would not offer (DISPUTE_CLOSED, CORRECTION_PENDING).
export function DisputeActions({ d }: { d: CreatorDisputeDetail }) {
  const { t } = useI18n();
  const mayAdjust = useCan("bp.adjust");
  const max = useSettings()?.creator_max_amount_lak ?? 2_000_000;
  const answer = useAnswerDispute();
  const noChange = useNoChange();
  const propose = useCashRequest();
  const [closing, setClosing] = useState(false);
  const [proposing, setProposing] = useState(false);
  const [amount, setAmount] = useState("");
  const [entry, setEntry] = useState("");
  if (!mayAdjust || d.status !== "open") return null;
  const pending = d.request?.status === "pending";
  const summary = (
    <span>
      <code>{d.user_id}</code> · {d.period_month} — {d.summary}
    </span>
  );
  return (
    <div className="flex flex-wrap gap-2">
      {!d.answered_at && (
        <Button
          variant="secondary"
          disabled={answer.isPending}
          onClick={async () => {
            try {
              await answer.mutateAsync(d.id);
              toast.success(t("disp.answered"));
            } catch (e) {
              toast.error(errorText(e, t));
            }
          }}
        >
          {t("disp.answer")}
        </Button>
      )}
      {!pending && (
        <>
          <Button variant="secondary" onClick={() => setClosing(true)}>
            {t("disp.noChange")}
          </Button>
          <Button variant="primary" onClick={() => setProposing(true)}>
            {t("disp.propose")}
          </Button>
        </>
      )}
      <ReasonDialog
        open={closing}
        onOpenChange={setClosing}
        title={t("disp.noChange")}
        summary={summary}
        confirmLabel={t("disp.noChange")}
        onConfirm={async (reason) => {
          await noChange.mutateAsync({ id: d.id, reason });
          toast.success(t("disp.noChangeDone"));
        }}
      />
      <ReasonDialog
        open={proposing}
        onOpenChange={setProposing}
        title={t("disp.propose")}
        summary={
          <span className="grid gap-1">
            {summary}
            <span className="text-muted">{t("disp.waits")}</span>
          </span>
        }
        confirmLabel={t("disp.propose")}
        extra={
          <>
            <Label>
              {t("disp.amountLak")}
              <Input inputMode="numeric" className="num" value={amount} onChange={(e) => setAmount(e.target.value)} />
            </Label>
            <Label>
              {t("disp.correctsEntry")}
              <Input inputMode="numeric" className="mono" value={entry} onChange={(e) => setEntry(e.target.value)} />
            </Label>
            <p className="m-0 text-sm text-muted">{t("disp.creatorReads")}</p>
          </>
        }
        checkExtra={() => {
          const n = parseLak(amount);
          if (n === null || n === 0 || Math.abs(n) > max) return t("disp.badAmount", { max: formatLAK(max) });
          return parseEntryId(entry) === null ? t("disp.badEntry") : null;
        }}
        onConfirm={async (reason) => {
          await propose.mutateAsync({
            user_id: d.user_id,
            amount: parseLak(amount) ?? 0,
            reason,
            creator_kind: "adjustment",
            dispute_id: d.id,
            corrects_entry_id: parseEntryId(entry) ?? undefined,
          });
          setAmount("");
          setEntry("");
          toast.success(t("disp.proposed"));
        }}
      />
    </div>
  );
}
