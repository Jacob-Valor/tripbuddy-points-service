import { useState } from "react";
import { toast } from "sonner";
import { Points } from "../../../components/MoneyCell";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { errorText } from "../../../lib/api/errors";
import { useI18n } from "../../../lib/i18n";
import { formatLAK } from "../../../lib/money";
import { useAuth, useCan } from "../../auth/SessionProvider";
import type { Session } from "../../auth/session";
import { type Adjustment, useApprove, useReject } from "../api";

// The request moves the signed-in staff member's own wallet (by sub or the pass's app_sub): it
// always waits for a second person (intent 0029), and the screens say so.
export function ownWallet(a: Pick<Adjustment, "user_id">, s: Session | null): boolean {
  return !!s && (a.user_id === s.subject || (s.appUser !== "" && a.user_id === s.appUser));
}

// Approve is never offered to the request's requester (SAME_APPROVER, also a database CHECK) nor
// to the owner of the wallet it moves (SELF_ADJUSTMENT); the server refuses both anyway. Either
// may still reject.
export function offersApprove(a: Pick<Adjustment, "requested_by" | "user_id">, s: Session | null): boolean {
  return a.requested_by !== s?.subject && !ownWallet(a, s);
}

// Approve / reject a pending request. The requester's Withdraw is the reject call: the server
// records it as withdrawn (T23 option (a)).
export function DecisionButtons({ a }: { a: Adjustment }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const mayApprove = useCan("bp.approve");
  const approve = useApprove();
  const reject = useReject();
  const [approving, setApproving] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const pending = a.status === "pending";
  // A refusal re-reads the request before it reaches the dialog (onError is awaited): an open dialog
  // stays, without the buttons, when someone else has decided it meanwhile.
  if (!pending && !approving && !rejecting) return null;
  // Why it waits, for everyone who can see it (a requester may lack bp.approve).
  if (!mayApprove) {
    return ownWallet(a, session) ? <p className="text-sm text-muted">{t("adj.ownWalletWaits")}</p> : null;
  }
  const own = a.requested_by === session?.subject;
  const summary = (
    <span>
      <code>{a.user_id}</code>:{" "}
      {a.target === "creator_cash" ? (
        `${formatLAK(a.amount)} (creator_cash · ${a.creator_kind})`
      ) : (
        <>
          <Points value={a.amount} /> {t("common.points")}
        </>
      )}{" "}
      — {a.reason} ({a.requested_by})
    </span>
  );
  return (
    <div className="flex gap-2">
      {pending && (
        <>
          {offersApprove(a, session) && (
            <Button variant="primary" onClick={() => setApproving(true)}>
              {t("adj.approve")}
            </Button>
          )}
          <Button variant="secondary" onClick={() => setRejecting(true)}>
            {own ? t("adj.withdraw") : t("adj.reject")}
          </Button>
          {(own || ownWallet(a, session)) && (
            <span className="self-center text-sm text-muted">
              {ownWallet(a, session) ? t("adj.ownWalletWaits") : t("adj.waitingOther")}
            </span>
          )}
        </>
      )}
      <Dialog open={approving} onOpenChange={setApproving} title={t("adj.approveTitle")}>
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
                await approve.mutateAsync(a.id);
                toast.success(t("adj.approved"));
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
          await reject.mutateAsync({ id: a.id, reason });
          toast.success(own ? t("adj.withdrawn") : t("adj.rejected"));
        }}
      />
    </div>
  );
}
