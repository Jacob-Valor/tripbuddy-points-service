import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { formatLAK } from "../../../lib/money";
import { useCan } from "../../auth/SessionProvider";
import { useCashRequest } from "../../creator-disputes/api";
import type { CreatorCashHold } from "../api";
import { useCreatorCashI18n as useI18n } from "../i18n";

// Intent 0045 req. 17 (bp.adjust): Release or Cancel the whole hold, through a creator cash request a
// second person approves. A hold with a live request shows it instead.
export function HoldActions({ h }: { h: CreatorCashHold }) {
  const { t } = useI18n();
  const mayAdjust = useCan("bp.adjust");
  const request = useCashRequest();
  const [kind, setKind] = useState<"hold_release" | "cancel_hold" | null>(null);
  if (h.request_status) {
    return (
      <span className="text-sm text-muted">
        {t(h.request_kind === "cancel_hold" ? "cash.cancelHold" : "cash.release")} · {t(`cash.request.${h.request_status}`)}
      </span>
    );
  }
  if (!mayAdjust) return null;
  return (
    <span className="flex gap-2">
      <Button variant="secondary" onClick={() => setKind("hold_release")}>
        {t("cash.release")}
      </Button>
      <Button variant="secondary" onClick={() => setKind("cancel_hold")}>
        {t("cash.cancelHold")}
      </Button>
      <ReasonDialog
        open={kind !== null}
        onOpenChange={(o) => !o && setKind(null)}
        title={t(kind === "cancel_hold" ? "cash.cancelTitle" : "cash.releaseTitle")}
        summary={
          <span className="grid gap-1">
            <span>
              <code>{h.user_id}</code> · {h.month} · <span className="num">{formatLAK(h.amount_lak)}</span>
            </span>
            <span className="text-muted">{t(kind === "cancel_hold" ? "cash.cancelHelp" : "cash.releaseHelp")}</span>
          </span>
        }
        confirmLabel={t(kind === "cancel_hold" ? "cash.cancelHold" : "cash.release")}
        danger={kind === "cancel_hold"}
        onConfirm={async (reason) => {
          if (!kind) return;
          await request.mutateAsync({ user_id: h.user_id, reason, creator_kind: kind, hold_id: h.id });
          toast.success(t("cash.requestSent"));
        }}
      />
    </span>
  );
}
