import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { errorText } from "../../../lib/api/errors";
import { formatLAK } from "../../../lib/money";
import { useApprove, useReject } from "../api";
import { usePayoutsI18n as useI18n } from "../i18n";
import { type Batch, batchActions } from "../payouts";
import { useViewer } from "./viewer";

// Screen 2: a second person approves the total shown or rejects; the requester sees only Withdraw
// and why (the server refuses SAME_APPROVER, and the database too).
export function BatchDecision({ batch }: { batch: Batch }) {
  const { t } = useI18n();
  const viewer = useViewer();
  const actions = batchActions(batch, viewer);
  const approve = useApprove();
  const reject = useReject();
  const [approving, setApproving] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const own = batch.requested_by === viewer.subject;
  const decidable = actions.includes("approve") || actions.includes("withdraw");
  // A refusal re-reads the batch before it reaches the dialog (onSettled is awaited): an open dialog
  // stays, without the buttons, when someone else has decided it meanwhile.
  if (!decidable && !approving && !rejecting) return null;
  const summary = t("pay.approveSummary", { n: batch.line_count, month: batch.period_month, total: formatLAK(batch.total_lak) });
  return (
    <div className="grid gap-2">
      {decidable && (
        <>
          {own && <p className="m-0 text-sm text-muted">{t("pay.secondPerson")}</p>}
          <div className="flex gap-2">
            {actions.includes("approve") && (
              <Button
                variant="primary"
                onClick={() => {
                  setError(null);
                  setApproving(true);
                }}
              >
                {t("adj.approve")}
              </Button>
            )}
            <Button onClick={() => setRejecting(true)}>{own ? t("adj.withdraw") : t("adj.reject")}</Button>
          </div>
        </>
      )}
      <Dialog open={approving} onOpenChange={setApproving} title={t("pay.approveTitle")}>
        <div className="rounded-control border border-line bg-raised p-3 text-sm">{summary}</div>
        {error && (
          <p role="alert" className="text-sm text-red">
            {error}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setApproving(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="primary"
            disabled={approve.isPending}
            onClick={async () => {
              setError(null);
              try {
                await approve.mutateAsync({ id: batch.id, total: batch.total_lak });
                toast.success(t("pay.approved"));
                setApproving(false);
              } catch (e) {
                setError(errorText(e, t));
              }
            }}
          >
            {t("adj.approve")}
          </Button>
        </div>
      </Dialog>
      <ReasonDialog
        open={rejecting}
        onOpenChange={setRejecting}
        title={own ? t("adj.withdraw") : t("adj.reject")}
        summary={summary}
        confirmLabel={own ? t("adj.withdraw") : t("adj.reject")}
        danger
        onConfirm={async (reason) => {
          await reject.mutateAsync({ id: batch.id, reason });
          toast.success(own ? t("adj.withdrawn") : t("pay.rejected"));
        }}
      />
    </div>
  );
}
