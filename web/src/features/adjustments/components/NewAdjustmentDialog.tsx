import { zodResolver } from "@hookform/resolvers/zod";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { toast } from "sonner";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { Input, Label, Textarea } from "../../../components/ui/input";
import { ApiError } from "../../../lib/api/errors";
import { useI18n } from "../../../lib/i18n";
import { formatLAK, formatPoints, pointsToLAK } from "../../../lib/money";
import { useCreateAdjustment } from "../api";
import { type NewAdjustmentInput, needsSecondPerson, newAdjustmentSchema } from "../schema";

export function NewAdjustmentDialog({ userId }: { userId?: string }) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const create = useCreateAdjustment();
  const [open, setOpen] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);
  const { register, handleSubmit, formState, control, reset } = useForm<
    NewAdjustmentInput,
    unknown,
    { user_id: string; amount: number; reason: string }
  >({
    resolver: zodResolver(newAdjustmentSchema),
    defaultValues: { user_id: userId ?? "", amount: "", reason: "" },
  });
  const amountRaw = useWatch({ control, name: "amount" });
  const amount = /^-?\d+$/.test(String(amountRaw).trim()) ? Number(amountRaw) : 0;

  const submit = handleSubmit(async (body) => {
    setServerError(null);
    try {
      const a = await create.mutateAsync(body);
      toast.success(a.status === "pending" ? t("adj.createdPending") : t("adj.createdApplied"));
      reset();
      setOpen(false);
      navigate({ to: "/adjustments/$adjustmentId", params: { adjustmentId: a.id } });
    } catch (e) {
      setServerError(e instanceof ApiError ? `${e.code}: ${e.message}` : String(e));
    }
  });

  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        {t("adj.new")}
      </Button>
      <Dialog open={open} onOpenChange={setOpen} title={t("adj.new")}>
        <form onSubmit={submit} className="grid gap-3">
          <Label>
            {t("adj.user")}
            <Input {...register("user_id")} aria-invalid={!!formState.errors.user_id} />
          </Label>
          <Label>
            {t("adj.amountHelp")}
            <Input inputMode="numeric" {...register("amount")} aria-invalid={!!formState.errors.amount} />
          </Label>
          {amount !== 0 && (
            <p className="text-sm">
              {formatPoints(amount)} {t("common.points")} = {formatLAK(pointsToLAK(amount))}
              {needsSecondPerson(amount) && <span className="ml-2 text-muted">· {t("adj.needsSecond")}</span>}
            </p>
          )}
          <Label>
            {t("common.reason")}
            <Textarea {...register("reason")} aria-invalid={!!formState.errors.reason} />
          </Label>
          {Object.keys(formState.errors).length > 0 && <p className="text-sm text-red">{t("adj.invalid")}</p>}
          {serverError && (
            <p role="alert" className="text-sm text-red">
              {serverError}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setOpen(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
              {t("common.confirm")}
            </Button>
          </div>
        </form>
      </Dialog>
    </>
  );
}
