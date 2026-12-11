import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { useAuth, useCan } from "../../auth/SessionProvider";
import { useApproveVoucherRefund, useRejectVoucherRefund, type VoucherRefund } from "../api";
import { refundErrorText } from "../errors";
import { useVoucherI18n as useI18n } from "../i18n";
import { offersRefundApprove, ownVoucher } from "../status";

export function RefundSummary({ r }: { r: VoucherRefund }) {
  const { t } = useI18n();
  return (
    <span>
      {t("vch.refund.summary", { id: `#${r.voucher_id}`, points: r.cost_points, user: r.user_id })} — {r.reason} ({r.requested_by}
      )
    </span>
  );
}

// Every voucher refund needs a second person (Spec §6): neither the requester nor the voucher's owner
// sees Approve (offersRefundApprove); the requester sees Withdraw instead of Reject.
export function RefundDecisionButtons({ r }: { r: VoucherRefund }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const mayApprove = useCan("bp.approve");
  const approve = useApproveVoucherRefund();
  const reject = useRejectVoucherRefund();
  const [approving, setApproving] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const decidable = r.status === "pending" && mayApprove;
  // A refusal re-reads the request before it reaches the dialog (onSettled is awaited): an open
  // dialog stays, without the buttons, when someone else has decided it meanwhile.
  if (!decidable && !approving && !rejecting) return null;
  const own = r.requested_by === session?.subject;
  return (
    <div className="flex flex-wrap gap-2">
      {decidable && (
        <>
          {offersRefundApprove(r, session) && (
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
          <Button variant="secondary" onClick={() => setRejecting(true)}>
            {own ? t("adj.withdraw") : t("adj.reject")}
          </Button>
          {(own || ownVoucher(r, session)) && (
            <span className="self-center text-sm text-muted">
              {ownVoucher(r, session) ? t("vch.refund.ownVoucher") : t("adj.waitingOther")}
            </span>
          )}
        </>
      )}
      <Dialog open={approving} onOpenChange={setApproving} title={t("vch.refund.approveTitle")}>
        <div className="rounded-control border border-line bg-raised p-3 text-sm">
          <RefundSummary r={r} />
        </div>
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
                await approve.mutateAsync(r.id);
                toast.success(t("vch.refund.approved"));
                setApproving(false);
              } catch (e) {
                setError(refundErrorText(e, t));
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
        summary={<RefundSummary r={r} />}
        confirmLabel={own ? t("adj.withdraw") : t("adj.reject")}
        danger
        onConfirm={async (reason) => {
          await reject.mutateAsync({ id: r.id, reason });
          toast.success(own ? t("adj.withdrawn") : t("vch.refund.rejected"));
        }}
      />
    </div>
  );
}
