import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { ApiError, errorText } from "../../../lib/api/errors";
import { formatLAK } from "../../../lib/money";
import { useAuth, useCan } from "../../auth/SessionProvider";
import { type FundsTranslate as Translate, useFundsI18n as useI18n } from "../../funds/i18n";
import { useApproveVendorPayment, useRejectVendorPayment } from "../api";
import type { VendorPayment } from "../vendors";

// A refused approval keeps the request pending: the refusals about the money (too much, payouts
// switched off) in the screen's words, the server's (and the step-up / MFA texts) for the rest.
export function vendorErrorText(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.code === "INSUFFICIENT_BALANCE") return t("vendors.insufficient");
  if (e instanceof ApiError && e.code === "PAYOUT_PAUSED") return t("vendors.payoutPaused");
  return errorText(e, t);
}

export function PaymentSummary({ p }: { p: VendorPayment }) {
  const { t } = useI18n();
  return (
    <span>
      {t(`vendors.kind.${p.kind}`)}: <code>{p.vendor_id}</code> {p.month}{" "}
      <span className="num font-semibold">{formatLAK(p.amount_lak)}</span> · {t("vendors.bankRef")}{" "}
      <code>{p.bank_reference}</code> — {p.reason} ({p.requested_by})
    </span>
  );
}

export type PaymentPick = { p: VendorPayment; action: "approve" | "reject" };

// The requester never sees Approve on their own request (the server refuses it with SAME_APPROVER
// and the database has a CHECK) and sees Withdraw instead of Reject.
export function PaymentDecisionButtons({ p, onPick }: { p: VendorPayment; onPick: (pick: PaymentPick) => void }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const mayApprove = useCan("bp.approve");
  if (p.status !== "pending" || !mayApprove) return null;
  const own = p.requested_by === session?.subject;
  return (
    <div className="flex gap-2">
      {!own && (
        <Button size="sm" variant="primary" onClick={() => onPick({ p, action: "approve" })}>
          {t("adj.approve")}
        </Button>
      )}
      <Button size="sm" variant="secondary" onClick={() => onPick({ p, action: "reject" })}>
        {own ? t("adj.withdraw") : t("adj.reject")}
      </Button>
    </div>
  );
}

// Rendered by the screen that lists the payments, not by their row: a refusal re-reads the payments
// before it reaches the dialog (onSettled is awaited), and the pending list drops a payment someone
// else decided meanwhile. The dialog keeps the payment it was opened on until staff close it.
export function PaymentDecisionDialog({ pick: { p, action }, onClose }: { pick: PaymentPick; onClose: () => void }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const approve = useApproveVendorPayment();
  const reject = useRejectVendorPayment();
  const [error, setError] = useState<string | null>(null);
  const own = p.requested_by === session?.subject;
  const onOpenChange = (open: boolean) => {
    if (!open) onClose();
  };
  if (action === "reject") {
    return (
      <ReasonDialog
        open
        onOpenChange={onOpenChange}
        title={own ? t("adj.withdraw") : t("adj.reject")}
        summary={<PaymentSummary p={p} />}
        confirmLabel={own ? t("adj.withdraw") : t("adj.reject")}
        danger
        onConfirm={async (reason) => {
          await reject.mutateAsync({ id: p.id, reason });
          toast.success(own ? t("adj.withdrawn") : t("vendors.rejected"));
        }}
      />
    );
  }
  return (
    <Dialog open onOpenChange={onOpenChange} title={t("vendors.approveTitle")}>
      <div className="rounded-control border border-line bg-raised p-3 text-sm">
        <PaymentSummary p={p} />
      </div>
      {error && (
        <p role="alert" className="text-sm text-red">
          {error}
        </p>
      )}
      <div className="flex justify-end gap-2">
        <Button variant="secondary" onClick={onClose}>
          {t("common.cancel")}
        </Button>
        <Button
          variant="primary"
          disabled={approve.isPending}
          onClick={async () => {
            setError(null);
            try {
              await approve.mutateAsync(p.id);
              toast.success(t("vendors.approved"));
              onClose();
            } catch (e) {
              setError(vendorErrorText(e, t));
            }
          }}
        >
          {t("adj.approve")}
        </Button>
      </div>
    </Dialog>
  );
}
