import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { formatLAK } from "../../../lib/money";
import { ownWallet } from "../../adjustments/components/DecisionButtons";
import { useAuth } from "../../auth/SessionProvider";
import { useApproveLine, useExcludeLine } from "../api";
import { type Line, lineActions, refusalText } from "../guarantee";
import { useGuaranteeI18n as useI18n } from "../i18n";

// Approve or Exclude one pending line (req. 9, 10). Both need a fresh sign-in: the points client
// asks for the authenticator code on STEP_UP_REQUIRED and sends the call again.
export function LineDecision({ line, switchOn }: { line: Line; switchOn: boolean }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const approve = useApproveLine();
  const exclude = useExcludeLine();
  const [approving, setApproving] = useState(false);
  const [excluding, setExcluding] = useState(false);
  const [error, setError] = useState<string | null>(null);
  if (line.outcome !== "pending") return null;
  if (ownWallet(line, session)) return <span className="text-sm text-muted">{t("gua.ownLine")}</span>;
  const actions = lineActions(line, switchOn, session);
  if (actions.length === 0) return null;
  const ref = { month: line.month, user: line.user_id };
  const summary = t("gua.summary", {
    user: line.user_id,
    month: line.month,
    topup: formatLAK(line.topup_lak ?? 0),
    earned: formatLAK(line.earned_lak),
    guarantee: formatLAK(line.guarantee_lak),
    posts: line.posts,
  });
  return (
    <div className="flex gap-2">
      {actions.includes("approve") && (
        <Button
          size="sm"
          variant="primary"
          onClick={() => {
            setError(null);
            setApproving(true);
          }}
        >
          {t("adj.approve")}
        </Button>
      )}
      <Button size="sm" variant="secondary" onClick={() => setExcluding(true)}>
        {t("gua.exclude")}
      </Button>
      <Dialog open={approving} onOpenChange={setApproving} title={t("gua.approveTitle")}>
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
                await approve.mutateAsync(ref);
                toast.success(t("gua.approved"));
                setApproving(false);
              } catch (e) {
                setError(refusalText(e, t));
              }
            }}
          >
            {t("adj.approve")}
          </Button>
        </div>
      </Dialog>
      <ReasonDialog
        open={excluding}
        onOpenChange={setExcluding}
        title={t("gua.excludeTitle")}
        summary={summary}
        confirmLabel={t("gua.exclude")}
        danger
        onConfirm={async (reason) => {
          try {
            await exclude.mutateAsync({ ...ref, reason });
          } catch (e) {
            throw new Error(refusalText(e, t));
          }
          toast.success(t("gua.excluded"));
        }}
      />
    </div>
  );
}
