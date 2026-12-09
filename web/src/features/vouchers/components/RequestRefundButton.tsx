import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { useCan } from "../../auth/SessionProvider";
import { useCreateVoucherRefund, type Voucher } from "../api";
import { useVoucherI18n as useI18n } from "../i18n";

// Support's side (bp.adjust): ask for the refund of a voucher the shop refused, with the ticket in
// the reason. Nothing moves until a second person approves.
export function RequestRefundButton({ v }: { v: Voucher }) {
  const { t } = useI18n();
  const may = useCan("bp.adjust");
  const create = useCreateVoucherRefund();
  const [open, setOpen] = useState(false);
  if (!may) return null;
  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        {t("vch.refund.request")}
      </Button>
      <ReasonDialog
        open={open}
        onOpenChange={setOpen}
        title={t("vch.refund.request")}
        summary={t("vch.refund.requestHelp", { n: v.cost_points })}
        confirmLabel={t("vch.refund.request")}
        onConfirm={async (reason) => {
          await create.mutateAsync({ voucher_id: v.id, reason });
          toast.success(t("vch.refund.requested"));
        }}
      />
    </>
  );
}
