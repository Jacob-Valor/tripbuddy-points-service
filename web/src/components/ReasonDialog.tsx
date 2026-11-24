import { zodResolver } from "@hookform/resolvers/zod";
import { type ReactNode, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { ApiError } from "../lib/api/errors";
import { useI18n } from "../lib/i18n";
import { reasonSchema } from "../lib/reason";
import { Button } from "./ui/button";
import { Dialog } from "./ui/dialog";
import { Label, Textarea } from "./ui/input";

const form = z.object({ reason: reasonSchema });

// Every money or switch write goes through here: before → after, a required reason, and the
// server's own error message when it refuses.
export function ReasonDialog({
  open,
  onOpenChange,
  title,
  summary,
  confirmLabel,
  danger,
  onConfirm,
  extra,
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
}) {
  const { t } = useI18n();
  const [serverError, setServerError] = useState<string | null>(null);
  const { register, handleSubmit, formState, reset } = useForm<z.infer<typeof form>>({
    resolver: zodResolver(form),
    defaultValues: { reason: "" },
  });
  const submit = handleSubmit(async ({ reason }) => {
    setServerError(null);
    try {
      await onConfirm(reason);
      reset();
      onOpenChange(false);
    } catch (e) {
      setServerError(e instanceof ApiError ? `${e.code}: ${e.message}` : e instanceof Error ? e.message : String(e));
    }
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={title}>
      <form onSubmit={submit} className="grid gap-4">
        <div className="rounded-control border border-line bg-raised p-3 text-sm">{summary}</div>
        {extra}
        <Label>
          {t("common.reason")}
          <Textarea autoFocus aria-invalid={!!formState.errors.reason} {...register("reason")} />
        </Label>
        {formState.errors.reason && <p className="text-sm text-red">{t("common.reason")}</p>}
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
