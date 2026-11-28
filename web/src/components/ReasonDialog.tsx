import { zodResolver } from "@hookform/resolvers/zod";
import { type ReactNode, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { useSettings } from "../features/auth/me";
import { errorText } from "../lib/api/errors";
import { useI18n } from "../lib/i18n";
import { reasonSchema } from "../lib/reason";
import { Button } from "./ui/button";
import { Dialog } from "./ui/dialog";
import { Label, Textarea } from "./ui/input";

type ReasonForm = { reason: string };

// Every money or switch write goes through here: before → after, a required reason, and the
// server's own error message when it refuses. The reason's minimum length is the server's
// (/me settings); until that is known any text is accepted and the server judges it.
export function ReasonDialog({
  open,
  onOpenChange,
  title,
  summary,
  confirmLabel,
  danger,
  onConfirm,
  extra,
  checkExtra,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  summary: ReactNode;
  confirmLabel: string;
  danger?: boolean;
  onConfirm: (reason: string) => Promise<void>;
  /** Fields that belong before the reason (the key when switching off a new one). */
  extra?: ReactNode;
  /** Checks the extra fields before anything is sent; the message it returns is shown under them and nothing is confirmed. */
  checkExtra?: () => string | null;
}) {
  const { t } = useI18n();
  const minLen = useSettings()?.min_reason_len;
  const [serverError, setServerError] = useState<string | null>(null);
  const [extraError, setExtraError] = useState<string | null>(null);
  const { register, handleSubmit, formState, reset } = useForm<ReasonForm>({
    resolver: zodResolver(z.object({ reason: reasonSchema(minLen ?? 1) })),
    defaultValues: { reason: "" },
  });
  const label = minLen === undefined ? t("common.reasonPlain") : t("common.reason", { n: minLen });
  const submit = handleSubmit(async ({ reason }) => {
    setServerError(null);
    const problem = checkExtra?.() ?? null;
    setExtraError(problem);
    if (problem) return;
    try {
      await onConfirm(reason);
      reset();
      onOpenChange(false);
    } catch (e) {
      setServerError(errorText(e, t));
    }
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={title}>
      <form onSubmit={submit} className="grid gap-4">
        <div className="rounded-control border border-line bg-raised p-3 text-sm">{summary}</div>
        {extra}
        {extraError && (
          <p role="alert" className="text-sm text-red">
            {extraError}
          </p>
        )}
        <Label>
          {label}
          <Textarea autoFocus aria-invalid={!!formState.errors.reason} {...register("reason")} />
        </Label>
        {formState.errors.reason && <p className="text-sm text-red">{label}</p>}
        {serverError && (
          <p role="alert" className="text-sm text-red">
            {serverError}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" variant={danger ? "danger" : "primary"} disabled={formState.isSubmitting}>
            {confirmLabel}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
