import { zodResolver } from "@hookform/resolvers/zod";
import { useNavigate } from "@tanstack/react-router";
import { Plus } from "lucide-react";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { toast } from "sonner";
import { Lak } from "../../../components/MoneyCell";
import { Button } from "../../../components/ui/button";
import { Sheet } from "../../../components/ui/dialog";
import { Input, Label, Textarea } from "../../../components/ui/input";
import { errorText } from "../../../lib/api/errors";
import { cn } from "../../../lib/cn";
import { useI18n } from "../../../lib/i18n";
import { formatPoints } from "../../../lib/money";
import { type Settings, useSettings } from "../../auth/me";
import { useAuth } from "../../auth/SessionProvider";
import { useCreateAdjustment } from "../api";
import { type NewAdjustmentInput, needsSecondPerson, newAdjustmentSchema } from "../schema";
import { ownWallet } from "./DecisionButtons";

// The form quotes the server's policy (threshold, cap, reason length), so it opens once /me has
// answered; until then the button is there but disabled.
export function NewAdjustmentDialog({ userId }: { userId?: string }) {
  const settings = useSettings();
  const { t } = useI18n();
  if (!settings) {
    return (
      <Button variant="primary" disabled>
        <Plus aria-hidden />
        {t("adj.new")}
      </Button>
    );
  }
  return <NewAdjustmentForm userId={userId} settings={settings} />;
}

// A side sheet keeps the list (and the wallet, when opened from one) in view (spec §8).
function NewAdjustmentForm({ userId, settings }: { userId?: string; settings: Settings }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const navigate = useNavigate();
  const create = useCreateAdjustment();
  const [open, setOpen] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);
  const { register, handleSubmit, formState, control, reset } = useForm<
    NewAdjustmentInput,
    unknown,
    { user_id: string; amount: number; reason: string }
  >({
    resolver: zodResolver(newAdjustmentSchema(settings)),
    defaultValues: { user_id: userId ?? "", amount: "", reason: "" },
  });
  const amountRaw = useWatch({ control, name: "amount" });
  const amount = /^-?\d+$/.test(String(amountRaw).trim()) ? Number(amountRaw) : 0;
  const userIdRaw = useWatch({ control, name: "user_id" });
  const second = needsSecondPerson(amount, settings) || ownWallet({ user_id: String(userIdRaw ?? "").trim() }, session);

  const submit = handleSubmit(async (body) => {
    setServerError(null);
    try {
      const a = await create.mutateAsync(body);
      toast.success(
        a.status !== "pending"
          ? t("adj.createdApplied")
          : ownWallet(a, session)
            ? t("adj.createdPendingOwn")
            : t("adj.createdPending"),
      );
      reset();
      setOpen(false);
      navigate({ to: "/adjustments/$adjustmentId", params: { adjustmentId: a.id } });
    } catch (e) {
      setServerError(errorText(e, t));
    }
  });

  // Closing throws away what was typed: the next open starts from this page's user, never a
  // half-filled points write from earlier.
  const close = () => {
    setOpen(false);
    setServerError(null);
    reset();
  };

  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        <Plus aria-hidden />
        {t("adj.new")}
      </Button>
      <Sheet
        open={open}
        onOpenChange={(o) => (o ? setOpen(true) : close())}
        title={t("adj.new")}
        description={t("adj.newHelp", { n: formatPoints(settings.approval_threshold) })}
      >
        <form onSubmit={submit} className="grid gap-5">
          <Label>
            {t("adj.user")}
            <Input className="mono" {...register("user_id")} aria-invalid={!!formState.errors.user_id} />
          </Label>
          <Label>
            {t("adj.amountHelp")}
            <Input inputMode="numeric" className="num" {...register("amount")} aria-invalid={!!formState.errors.amount} />
          </Label>
          <div
            aria-live="polite"
            className={cn(
              "grid gap-1 rounded-control border p-4 text-sm",
              amount === 0
                ? "border-line bg-raised text-muted"
                : second
                  ? "border-orange/40 bg-orange-bg"
                  : "border-line bg-raised",
            )}
          >
            {amount === 0 ? (
              t("adj.previewEmpty")
            ) : (
              <>
                <span className="text-lg font-semibold">
                  <span className={cn("num", amount < 0 ? "text-red" : "text-green")}>
                    {amount > 0 ? "+" : ""}
                    {formatPoints(amount)}
                  </span>{" "}
                  {t("common.points")} <Lak points={amount} prefix="= " className="text-muted" />
                </span>
                <span className={second ? "font-semibold text-orange" : "text-ink-2"}>
                  {second ? t("adj.needsSecond") : t("adj.appliesNow")}
                </span>
              </>
            )}
          </div>
          <Label>
            {t("common.reason", { n: settings.min_reason_len })}
            <Textarea {...register("reason")} aria-invalid={!!formState.errors.reason} />
          </Label>
          {Object.keys(formState.errors).length > 0 && (
            <p className="m-0 text-sm text-red">{t("adj.invalid", { max: formatPoints(settings.max_amount) })}</p>
          )}
          {serverError && (
            <p role="alert" className="m-0 text-sm text-red">
              {serverError}
            </p>
          )}
          <div className="flex justify-end gap-2 border-t border-line pt-4">
            <Button onClick={close}>{t("common.cancel")}</Button>
            <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
              {second ? t("adj.sendForApproval") : t("adj.applyNow")}
            </Button>
          </div>
        </form>
      </Sheet>
    </>
  );
}
