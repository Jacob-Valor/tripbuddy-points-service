import { useState } from "react";
import { toast } from "sonner";
import { Points } from "../../../components/MoneyCell";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { ApiError, errorText } from "../../../lib/api/errors";
import { formatLAK } from "../../../lib/money";
import { useAuth, useCan } from "../../auth/SessionProvider";
import { type FundsTranslate as Translate, useFundsI18n as useI18n } from "../../funds/i18n";
import { type Issue, useApproveIssue, useRejectIssue } from "../api";

// A refused approval keeps the request pending; the screen says why in its own words for the one
// refusal that is about the money (the account holds too little), the server's for the rest, and
// the existing step-up / MFA text (the dialog stays open to retry after signing in again).
export function issueErrorText(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.code === "INSUFFICIENT_BALANCE") return t("issues.insufficient");
  return errorText(e, t);
}

// The summary is built from GET /issues/{id} (the page's query), never from a list row.
export function IssueSummary({ i }: { i: Issue }) {
  const { t } = useI18n();
  return (
    <span>
      {t(`issues.kind.${i.kind}`)}: {i.from_account && <code>{i.from_account} → </code>}
      <code>{i.account_id}</code> <Points value={i.amount} signed /> {t("common.points")}
      {i.lak_paid > 0 && <> ({formatLAK(i.lak_paid)})</>} — {i.reason} ({i.requested_by})
    </span>
  );
}

// The requester never sees Approve on their own request (the server refuses it with SAME_APPROVER
// and the database has a CHECK) and sees Withdraw instead of Reject.
export function IssueDecisionButtons({ i }: { i: Issue }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const mayApprove = useCan("bp.approve");
  const approve = useApproveIssue();
  const reject = useRejectIssue();
  const [approving, setApproving] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const decidable = i.status === "pending" && mayApprove;
  // A refusal re-reads the request before it reaches the dialog (onSettled is awaited): an open
  // dialog stays, without the buttons, when someone else has decided it meanwhile.
  if (!decidable && !approving && !rejecting) return null;
  const own = i.requested_by === session?.subject;
  return (
    <div className="flex gap-2">
      {decidable && (
        <>
          {!own && (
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
          {own && <span className="self-center text-sm text-muted">{t("adj.waitingOther")}</span>}
        </>
      )}
      <Dialog open={approving} onOpenChange={setApproving} title={t("issues.approveTitle")}>
        <div className="rounded-control border border-line bg-raised p-3 text-sm">
          <IssueSummary i={i} />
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
                await approve.mutateAsync(i.id);
                toast.success(t("issues.approved"));
                setApproving(false);
              } catch (e) {
                setError(issueErrorText(e, t));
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
        summary={<IssueSummary i={i} />}
        confirmLabel={own ? t("adj.withdraw") : t("adj.reject")}
        danger
        onConfirm={async (reason) => {
          await reject.mutateAsync({ id: i.id, reason });
          toast.success(own ? t("adj.withdrawn") : t("issues.rejected"));
        }}
      />
    </div>
  );
}
