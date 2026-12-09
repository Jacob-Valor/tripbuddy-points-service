import { zodResolver } from "@hookform/resolvers/zod";
import { Link, useNavigate } from "@tanstack/react-router";
import { Plus } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { Button } from "../../../components/ui/button";
import { Sheet } from "../../../components/ui/dialog";
import { Input, Label, Select } from "../../../components/ui/input";
import { ApiError, errorText } from "../../../lib/api/errors";
import { formatPoints } from "../../../lib/money";
import { sortAccounts } from "../../accounts/accounts";
import { useAccounts } from "../../accounts/api";
import { type Settings, useSettings } from "../../auth/me";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import { type NewCampaignBody, useCreateCampaign } from "../api";
import { type NewCampaignInput, newCampaignSchema } from "../schema";

export function NewCampaignDialog() {
  const settings = useSettings();
  const { t } = useI18n();
  if (!settings) {
    return (
      <Button variant="primary" disabled>
        <Plus aria-hidden />
        {t("campaigns.new")}
      </Button>
    );
  }
  return <NewCampaignForm settings={settings} />;
}

const defaults: NewCampaignInput = { sponsor_account: "", activity: "", quota: "", points: "", starts: "", ends: "" };

function NewCampaignForm({ settings }: { settings: Settings }) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const create = useCreateCampaign();
  const [open, setOpen] = useState(false);
  const accounts = useAccounts({ enabled: open });
  const sponsors = sortAccounts(accounts.data ?? []).filter((a) => a.kind === "sponsor");
  const [serverError, setServerError] = useState<{ text: string; refundOf?: string } | null>(null);
  const { register, handleSubmit, formState, reset, getValues } = useForm<NewCampaignInput, unknown, NewCampaignBody>({
    resolver: zodResolver(newCampaignSchema(settings)),
    defaultValues: defaults,
  });
  const submit = handleSubmit(async (body) => {
    setServerError(null);
    try {
      const c = await create.mutateAsync(body);
      toast.success(t("campaigns.created"));
      reset(defaults);
      setOpen(false);
      navigate({ to: "/campaigns/$campaignId", params: { campaignId: c.id } });
    } catch (e) {
      const refund = e instanceof ApiError && e.code === "REFUND_PENDING";
      setServerError({ text: errorText(e, t), refundOf: refund ? getValues("sponsor_account") : undefined });
    }
  });
  const close = () => {
    setOpen(false);
    setServerError(null);
    reset(defaults);
  };
  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        <Plus aria-hidden />
        {t("campaigns.new")}
      </Button>
      <Sheet
        open={open}
        onOpenChange={(o) => (o ? setOpen(true) : close())}
        title={t("campaigns.new")}
        description={t("campaigns.newHelp")}
      >
        <form onSubmit={submit} className="grid gap-5">
          <Label>
            {t("campaigns.sponsor")}
            <Select className="mono" {...register("sponsor_account")} aria-invalid={!!formState.errors.sponsor_account}>
              <option value="">—</option>
              {sponsors.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.id} ({formatPoints(a.balance)})
                </option>
              ))}
            </Select>
          </Label>
          <Label>
            {t("campaigns.activity")}
            <Input className="mono" {...register("activity")} aria-invalid={!!formState.errors.activity} />
          </Label>
          <Label>
            {t("campaigns.quotaHelp", { max: formatPoints(settings.campaign_max_quota_per_user_day) })}
            <Input inputMode="numeric" className="num" {...register("quota")} aria-invalid={!!formState.errors.quota} />
          </Label>
          <Label>
            {t("campaigns.pointsHelp")}
            <Input inputMode="numeric" className="num" {...register("points")} aria-invalid={!!formState.errors.points} />
          </Label>
          <Label>
            {t("campaigns.startsVientiane")}
            <Input type="datetime-local" {...register("starts")} aria-invalid={!!formState.errors.starts} />
          </Label>
          <Label>
            {t("campaigns.endsVientiane")}
            <Input type="datetime-local" {...register("ends")} aria-invalid={!!formState.errors.ends} />
          </Label>
          {Object.keys(formState.errors).length > 0 && (
            <p className="m-0 text-sm text-red">
              {t("campaigns.invalid", { max: formatPoints(settings.campaign_max_quota_per_user_day) })}
            </p>
          )}
          {serverError && (
            <p role="alert" className="m-0 text-sm text-red">
              {serverError.text}{" "}
              {serverError.refundOf && (
                <Link to="/issues" search={{ status: "pending", account: serverError.refundOf }} className="underline">
                  {t("campaigns.openRefund")}
                </Link>
              )}
            </p>
          )}
          <div className="flex justify-end gap-2 border-t border-line pt-4">
            <Button onClick={close}>{t("common.cancel")}</Button>
            <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
              {t("campaigns.create")}
            </Button>
          </div>
        </form>
      </Sheet>
    </>
  );
}
