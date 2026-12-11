import { MessageSquareWarning } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Label, Select } from "../../../components/ui/input";
import { formatLAK } from "../../../lib/money";
import { useCan } from "../../auth/SessionProvider";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import { useCloseVendorDispute, useOpenVendorDispute } from "../api";
import type { VendorDispute, VendorStatement } from "../vendors";

// Records a mistake the vendor reported on this statement; a chosen voucher's line is held from
// payment until the dispute is closed. One person is enough: no money moves.
export function OpenDisputeButton({ s }: { s: VendorStatement }) {
  const { t } = useI18n();
  const mayWrite = useCan("bp.adjust");
  const open = useOpenVendorDispute();
  const [show, setShow] = useState(false);
  const [voucher, setVoucher] = useState("");
  if (!mayWrite) return null;
  const free = s.lines.filter((l) => !l.open_dispute);
  return (
    <>
      <Button variant="secondary" onClick={() => setShow(true)}>
        <MessageSquareWarning aria-hidden />
        {t("vendors.openDispute")}
      </Button>
      <ReasonDialog
        open={show}
        onOpenChange={(o) => {
          setShow(o);
          if (!o) setVoucher("");
        }}
        title={t("vendors.openDispute")}
        summary={
          <span>
            <code>{s.vendor_id}</code> {s.month} — {t("vendors.disputeHelp")}
          </span>
        }
        confirmLabel={t("vendors.openDispute")}
        extra={
          <Label>
            {t("vendors.voucherOptional")}
            <Select className="mono" value={voucher} onChange={(e) => setVoucher(e.target.value)}>
              <option value="">{t("vendors.noVoucher")}</option>
              {free.map((l) => (
                <option key={l.voucher_id} value={String(l.voucher_id)}>
                  #{l.voucher_id} · {formatLAK(l.share_lak)}
                </option>
              ))}
            </Select>
          </Label>
        }
        onConfirm={async (reason) => {
          await open.mutateAsync({
            vendor_id: s.vendor_id,
            month: s.month,
            reason,
            ...(voucher ? { voucher_id: Number(voucher) } : {}),
          });
          toast.success(t("vendors.disputeOpened"));
          setVoucher("");
        }}
      />
    </>
  );
}

export function CloseDisputeButton({ d }: { d: VendorDispute }) {
  const { t } = useI18n();
  const mayWrite = useCan("bp.adjust");
  const close = useCloseVendorDispute();
  const [show, setShow] = useState(false);
  const closable = d.status === "open" && mayWrite;
  // A refusal re-reads the statement before it reaches the dialog (onSettled is awaited): an open
  // dialog stays, without the button, when someone else has closed the dispute meanwhile.
  if (!closable && !show) return null;
  return (
    <>
      {closable && (
        <Button size="sm" variant="secondary" onClick={() => setShow(true)}>
          {t("vendors.closeDispute")}
        </Button>
      )}
      <ReasonDialog
        open={show}
        onOpenChange={setShow}
        title={t("vendors.closeDispute")}
        summary={
          <span>
            {d.voucher_id ? `#${d.voucher_id} · ${formatLAK(d.held_lak)} — ` : ""}
            {d.reason} ({d.opened_by})
          </span>
        }
        confirmLabel={t("vendors.closeDispute")}
        onConfirm={async (reason) => {
          await close.mutateAsync({ id: d.id, reason });
          toast.success(t("vendors.disputeClosed"));
        }}
      />
    </>
  );
}
