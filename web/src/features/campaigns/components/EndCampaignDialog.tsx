import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { formatPoints } from "../../../lib/money";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import { type CampaignDetail, useEndCampaign } from "../api";

// Up to max points per refund request, as the server splits them.
export function refundCount(balance: number, max: number): number {
  return balance > 0 ? Math.ceil(balance / max) : 0;
}

// Ending asks the sponsor's unused points back in refund requests a second person approves; nothing
// moves here. The campaign page is read again and lists the requests the end made.
export function EndCampaignDialog({ c, maxAmount }: { c: CampaignDetail; maxAmount: number }) {
  const { t } = useI18n();
  const end = useEndCampaign();
  const [open, setOpen] = useState(false);
  const active = c.status === "active";
  // A refusal re-reads the campaign before it reaches the dialog (onSettled is awaited): an open
  // dialog stays, without the button, when someone else has ended it meanwhile.
  if (!active && !open) return null;
  return (
    <>
      {active && (
        <Button variant="danger" onClick={() => setOpen(true)}>
          {t("campaigns.end")}
        </Button>
      )}
      <ReasonDialog
        open={open}
        onOpenChange={setOpen}
        title={t("campaigns.endTitle")}
        summary={t("campaigns.endSummary", { n: formatPoints(c.sponsor_balance), m: refundCount(c.sponsor_balance, maxAmount) })}
        confirmLabel={t("campaigns.end")}
        danger
        onConfirm={async (reason) => {
          const e = await end.mutateAsync({ id: c.id, reason });
          toast.success(t("campaigns.ended", { m: e.refunds.length }));
        }}
      />
    </>
  );
}
