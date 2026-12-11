import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { Input, Label } from "../../../components/ui/input";
import { errorText } from "../../../lib/api/errors";
import { formatLAK } from "../../../lib/money";
import { useRecordFailed, useRecordPaid } from "../api";
import { usePayoutsI18n as useI18n } from "../i18n";
import { type Batch, heldAfter, type Line, lineActions } from "../payouts";
import { useViewer } from "./viewer";

const BANK_REF = /^.{1,128}$/;

// Screen 4: Paid with the bank reference, Failed with a reason, or the approver's "Confirm transfer
// already made" (reason and fresh sign-in, which the points client asks for). A Paid refused with
// CREATOR_HELD holds the line from then on.
export function RecordButtons({ batch, line, held }: { batch: Pick<Batch, "id">; line: Line; held: boolean }) {
  const { t } = useI18n();
  const [refusedHeld, setRefusedHeld] = useState(false);
  const actions = lineActions(line, held || refusedHeld, useViewer());
  const paid = useRecordPaid();
  const failed = useRecordFailed();
  const [open, setOpen] = useState<"paid" | "failed" | "confirm" | null>(null);
  const [ref, setRef] = useState("");
  const [error, setError] = useState<string | null>(null);
  // A refusal re-reads the batch before it reaches the dialog (onSettled is awaited): an open dialog
  // stays, without the buttons, when someone else has recorded the line meanwhile.
  if (actions.length === 0 && open === null) return null;
  const summary = t("pay.lineSummary", {
    user: line.user_id,
    net: formatLAK(line.net_lak),
    bank: line.bank,
    last4: line.account_last4,
  });
  const refField = (
    <Label>
      {t("pay.bankRef")}
      <Input className="mono" value={ref} maxLength={128} onChange={(e) => setRef(e.target.value)} />
    </Label>
  );
  const show = (a: "paid" | "failed" | "confirm") => {
    setRef("");
    setError(null);
    setOpen(a);
  };
  return (
    <div className="flex flex-wrap gap-2">
      {actions.includes("paid") && (
        <Button size="sm" variant="primary" onClick={() => show("paid")}>
          {t("pay.paid")}
        </Button>
      )}
      {actions.includes("failed") && (
        <Button size="sm" onClick={() => show("failed")}>
          {t("pay.failed")}
        </Button>
      )}
      {actions.includes("confirm") && (
        <Button size="sm" onClick={() => show("confirm")}>
          {t("pay.confirm")}
        </Button>
      )}
      <Dialog open={open === "paid"} onOpenChange={(o) => setOpen(o ? "paid" : null)} title={t("pay.paidTitle")}>
        <form
          className="grid gap-4"
          onSubmit={async (e) => {
            e.preventDefault();
            if (!BANK_REF.test(ref.trim())) return setError(t("pay.bankRefRequired"));
            try {
              await paid.mutateAsync({ id: batch.id, user: line.user_id, bank_reference: ref.trim() });
              toast.success(t("pay.recorded", { user: line.user_id }));
              setOpen(null);
            } catch (err) {
              setRefusedHeld((h) => heldAfter(h, err));
              setError(errorText(err, t));
            }
          }}
        >
          <div className="rounded-control border border-line bg-raised p-3 text-sm">{summary}</div>
          {refField}
          {error && (
            <p role="alert" className="text-sm text-red">
              {error}
            </p>
          )}
          {refusedHeld && <p className="m-0 text-sm">{t("pay.heldRefused")}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setOpen(null)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={paid.isPending}>
              {t("pay.paid")}
            </Button>
          </div>
        </form>
      </Dialog>
      <ReasonDialog
        open={open === "failed"}
        onOpenChange={(o) => setOpen(o ? "failed" : null)}
        title={t("pay.failedTitle")}
        summary={summary}
        confirmLabel={t("pay.failed")}
        danger
        onConfirm={async (reason) => {
          await failed.mutateAsync({ id: batch.id, user: line.user_id, reason });
          toast.success(t("pay.recordedFailed"));
        }}
      />
      <ReasonDialog
        open={open === "confirm"}
        onOpenChange={(o) => setOpen(o ? "confirm" : null)}
        title={t("pay.confirmTitle")}
        summary={summary}
        confirmLabel={t("pay.confirm")}
        extra={refField}
        checkExtra={() => (BANK_REF.test(ref.trim()) ? null : t("pay.bankRefRequired"))}
        onConfirm={async (reason) => {
          await paid.mutateAsync({ id: batch.id, user: line.user_id, bank_reference: ref.trim(), confirm_reason: reason });
          toast.success(t("pay.recorded", { user: line.user_id }));
        }}
      />
    </div>
  );
}
