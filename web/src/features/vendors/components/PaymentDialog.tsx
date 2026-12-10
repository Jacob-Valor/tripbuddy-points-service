import { zodResolver } from "@hookform/resolvers/zod";
import { Banknote } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { Button } from "../../../components/ui/button";
import { Sheet } from "../../../components/ui/dialog";
import { Input, Label, Select, Textarea } from "../../../components/ui/input";
import { vendorPaymentKindValues } from "../../../lib/api/generated/admin";
import { formatLAK } from "../../../lib/money";
import type { Settings } from "../../auth/me";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import { useRequestVendorPayment } from "../api";
import { type PaymentBody, type PaymentInput, paymentSchema, type VendorStatement } from "../vendors";
import { vendorErrorText } from "./PaymentDecisionButtons";

// Records the bank transfer for one statement; the server re-checks every number and a second
// person approves before any line is written.
export function PaymentDialog({ s, settings }: { s: VendorStatement; settings: Settings }) {
  const { t } = useI18n();
  const create = useRequestVendorPayment();
  const [open, setOpen] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);
  const defaults: PaymentInput = {
    kind: "payment",
    amount: String(Math.max(s.payable_now_lak, 0)),
    bank_reference: "",
    reason: "",
  };
  const { register, handleSubmit, formState, reset } = useForm<PaymentInput, unknown, PaymentBody>({
    resolver: zodResolver(paymentSchema(settings, s.vendor_id, s.month, s.payable_now_lak)),
    defaultValues: defaults,
  });
  const close = () => {
    setOpen(false);
    setServerError(null);
    reset(defaults);
  };
  const submit = handleSubmit(async (body) => {
    setServerError(null);
    try {
      await create.mutateAsync(body);
      toast.success(t("vendors.created"));
      close();
    } catch (e) {
      setServerError(vendorErrorText(e, t));
    }
  });
  return (
    <>
      <Button variant="primary" disabled={!s.ready} onClick={() => setOpen(true)}>
        <Banknote aria-hidden />
        {t("vendors.requestPayment")}
      </Button>
      <Sheet
        open={open}
        onOpenChange={(o) => (o ? setOpen(true) : close())}
        title={`${t("vendors.requestPayment")}: ${s.vendor_id} ${s.month}`}
        description={t("vendors.requestHelp")}
      >
        <form onSubmit={submit} className="grid gap-5">
          <Label>
            {t("vendors.kindLabel")}
            <Select {...register("kind")}>
              {vendorPaymentKindValues.map((k) => (
                <option key={k} value={k}>
                  {t(`vendors.kind.${k}`)}
                </option>
              ))}
            </Select>
          </Label>
          <Label>
            {t("vendors.amount", { max: formatLAK(Math.max(s.payable_now_lak, 0)) })}
            <Input inputMode="numeric" className="num" {...register("amount")} aria-invalid={!!formState.errors.amount} />
          </Label>
          <Label>
            {t("vendors.bankReference")}
            <Input
              className="mono"
              maxLength={128}
              {...register("bank_reference")}
              aria-invalid={!!formState.errors.bank_reference}
            />
          </Label>
          <Label>
            {t("common.reason", { n: settings.min_reason_len })}
            <Textarea {...register("reason")} aria-invalid={!!formState.errors.reason} />
          </Label>
          {Object.keys(formState.errors).length > 0 && (
            <p role="alert" className="m-0 text-sm text-red">
              {t("vendors.invalid")}
            </p>
          )}
          {serverError && (
            <p role="alert" className="m-0 text-sm text-red">
              {serverError}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={close}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={create.isPending}>
              {t("vendors.requestPayment")}
            </Button>
          </div>
        </form>
      </Sheet>
    </>
  );
}
