import { zodResolver } from "@hookform/resolvers/zod";
import { type ReactNode, useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { Label, Textarea } from "../../../components/ui/input";
import { ApiError, errorText } from "../../../lib/api/errors";
import { useSettings } from "../../auth/me";
import { useAuth, useCan } from "../../auth/SessionProvider";
import { type Review, useApproveReview, useRejectReview } from "../api";
import { type ReviewsKey, type ReviewsTranslate, useReviewsI18n as useI18n } from "../i18n";
import { type ApproveReasonInput, approveReasonSchema } from "../schema";
import { approveEffect, decisionMessage, isDecidable, ownReview, refusalHint, rejectEffect } from "../status";

// The contract's minimum for a review decision's reason, until /me has answered.
const CONTRACT_MIN_REASON = 5;

// Approve / reject a queued review. Shown with bp.adjust only, never on the staff member's own
// review (SELF_ADJUSTMENT); the server checks both anyway.
export function DecisionButtons({ r }: { r: Review }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const mayDecide = useCan("bp.adjust");
  const reject = useRejectReview();
  const [approving, setApproving] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  const decidable = isDecidable(r) && mayDecide;
  // A refusal re-reads the review before it reaches the dialog (onError is awaited): an open dialog
  // stays, without the buttons, when someone else has decided it meanwhile.
  if (!decidable && !approving && !rejecting) return null;
  if (ownReview(r, session)) return <p className="text-sm text-muted">{t("rev.ownReview")}</p>;
  const summary = (effect: ReviewsKey) => (
    <span className="grid gap-1">
      <span>
        <code>{r.review_id}</code> · <code>{r.user_id}</code>
      </span>
      <span>{t(effect)}</span>
    </span>
  );
  return (
    <div className="flex gap-2">
      {decidable && (
        <>
          <Button variant="primary" onClick={() => setApproving(true)}>
            {t("adj.approve")}
          </Button>
          <Button variant="secondary" onClick={() => setRejecting(true)}>
            {t("adj.reject")}
          </Button>
        </>
      )}
      <ApproveDialog r={r} open={approving} onOpenChange={setApproving} summary={summary(approveEffect(r))} />
      <ReasonDialog
        open={rejecting}
        onOpenChange={setRejecting}
        title={t("rev.rejectTitle")}
        summary={summary(rejectEffect(r))}
        confirmLabel={t("adj.reject")}
        danger
        onConfirm={async (reason) => {
          try {
            const d = await reject.mutateAsync({ id: r.review_id, reason });
            const m = decisionMessage(d);
            toast.success(t(m.key, m.vars));
          } catch (e) {
            throw withHint(e, t);
          }
        }}
      />
    </div>
  );
}

// The server's "CODE: message", followed by what it means here (the earn switch is off, someone
// else already decided).
function withHint(e: unknown, t: ReviewsTranslate): Error {
  const hint = refusalHint(e instanceof ApiError ? e.code : undefined);
  return new Error(hint ? `${errorText(e, t)} — ${t(hint)}` : errorText(e, t));
}

function ApproveDialog({
  r,
  open,
  onOpenChange,
  summary,
}: {
  r: Review;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  summary: ReactNode;
}) {
  const { t } = useI18n();
  const minLen = useSettings()?.min_reason_len ?? CONTRACT_MIN_REASON;
  const approve = useApproveReview();
  const [error, setError] = useState<string | null>(null);
  const { register, handleSubmit, formState, reset } = useForm<ApproveReasonInput, unknown, { reason?: string }>({
    resolver: zodResolver(approveReasonSchema(minLen)),
    defaultValues: { reason: "" },
  });
  const close = (o: boolean) => {
    if (!o) {
      setError(null);
      reset();
    }
    onOpenChange(o);
  };
  const submit = handleSubmit(async ({ reason }) => {
    setError(null);
    try {
      const d = await approve.mutateAsync({ id: r.review_id, reason });
      const m = decisionMessage(d);
      toast.success(t(m.key, m.vars));
      close(false);
    } catch (e) {
      setError(withHint(e, t).message);
    }
  });
  const label = t("rev.approveReason", { n: minLen });
  return (
    <Dialog open={open} onOpenChange={close} title={t("rev.approveTitle")}>
      <form onSubmit={submit} className="grid gap-4">
        <div className="rounded-control border border-line bg-raised p-3 text-sm">{summary}</div>
        <Label>
          {label}
          <Textarea aria-invalid={!!formState.errors.reason} {...register("reason")} />
        </Label>
        {formState.errors.reason && <p className="text-sm text-red">{label}</p>}
        {error && (
          <p role="alert" className="text-sm text-red">
            {error}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => close(false)}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
            {t("adj.approve")}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
