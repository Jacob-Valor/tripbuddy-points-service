import { zodResolver } from "@hookform/resolvers/zod";
import { useNavigate } from "@tanstack/react-router";
import { Plus } from "lucide-react";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { toast } from "sonner";
import { Button } from "../../../components/ui/button";
import { Sheet } from "../../../components/ui/dialog";
import { Input, Label, Select, Textarea } from "../../../components/ui/input";
import { issueKindValues } from "../../../lib/api/generated/admin";
import { formatLAK, formatPoints } from "../../../lib/money";
import { useAccounts } from "../../accounts/api";
import { type Settings, useSettings } from "../../auth/me";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import { type NewIssueBody, useCreateIssue } from "../api";
import { lakLine, NEW_SPONSOR, type NewIssueInput, newIssueSchema, RESERVE, sourcesFor, targetsFor } from "../schema";
import { issueErrorText } from "./IssueDecisionButtons";

// The form quotes the server's policy (cap, sponsor price, reason length), so it opens once /me has
// answered. `account` prefills the target (the account page's button).
export function NewIssueDialog({ account }: { account?: string }) {
  const settings = useSettings();
  const { t } = useI18n();
  if (!settings) {
    return (
      <Button variant="primary" disabled>
        <Plus aria-hidden />
        {t("issues.new")}
      </Button>
    );
  }
  return <NewIssueForm account={account} settings={settings} />;
}

function NewIssueForm({ account, settings }: { account?: string; settings: Settings }) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const create = useCreateIssue();
  const [open, setOpen] = useState(false);
  const accounts = useAccounts({ enabled: open });
  const [serverError, setServerError] = useState<string | null>(null);
  const defaults: NewIssueInput = { kind: "issue", account: account ?? "", sponsor: "", from: "", amount: "", reason: "" };
  const { register, handleSubmit, formState, control, reset } = useForm<NewIssueInput, unknown, NewIssueBody>({
    resolver: zodResolver(newIssueSchema(settings)),
    defaultValues: defaults,
  });
  const [kind, target, sponsor, from, amountRaw] = useWatch({ control, name: ["kind", "account", "sponsor", "from", "amount"] });
  const list = accounts.data ?? [];
  const targets = targetsFor(kind, list, from);
  const amount = /^\d+$/.test(String(amountRaw).trim()) ? Number(amountRaw) : 0;
  const lak = lakLine(kind, target === NEW_SPONSOR ? `sponsor:${sponsor}` : target, amount, settings);

  const submit = handleSubmit(async (body) => {
    setServerError(null);
    try {
      const i = await create.mutateAsync(body);
      toast.success(t("issues.created"));
      reset(defaults);
      setOpen(false);
      navigate({ to: "/issues/$issueId", params: { issueId: i.id } });
    } catch (e) {
      setServerError(issueErrorText(e, t));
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
        {t("issues.new")}
      </Button>
      <Sheet
        open={open}
        onOpenChange={(o) => (o ? setOpen(true) : close())}
        title={t("issues.new")}
        description={t("issues.newHelp")}
      >
        <form onSubmit={submit} className="grid gap-5">
          <Label>
            {t("issues.kindLabel")}
            <Select {...register("kind")}>
              {issueKindValues.map((k) => (
                <option key={k} value={k}>
                  {t(`issues.kind.${k}`)}
                </option>
              ))}
            </Select>
          </Label>
          {kind === "reserve_topup" && (
            <Label>
              {t("issues.from")}
              <Input className="mono" value={RESERVE} readOnly />
            </Label>
          )}
          {kind === "reclass" && (
            <Label>
              {t("issues.from")}
              <Select className="mono" {...register("from")} aria-invalid={!!formState.errors.from}>
                <option value="">—</option>
                {sourcesFor(list).map((id) => (
                  <option key={id} value={id}>
                    {id}
                  </option>
                ))}
              </Select>
            </Label>
          )}
          <Label>
            {t("issues.to")}
            <Select className="mono" {...register("account")} aria-invalid={!!formState.errors.account}>
              <option value="">—</option>
              {account && !targets.includes(account) && <option value={account}>{account}</option>}
              {targets.map((id) => (
                <option key={id} value={id}>
                  {id}
                </option>
              ))}
              {kind === "issue" && <option value={NEW_SPONSOR}>{t("issues.newSponsor")}</option>}
            </Select>
          </Label>
          {kind === "issue" && target === NEW_SPONSOR && (
            <Label>
              {t("issues.sponsorId")}
              <Input className="mono" {...register("sponsor")} aria-invalid={!!formState.errors.sponsor} />
            </Label>
          )}
          <Label>
            {t("issues.amount", { max: formatPoints(settings.issue_max_amount) })}
            <Input inputMode="numeric" className="num" {...register("amount")} aria-invalid={!!formState.errors.amount} />
          </Label>
          <p aria-live="polite" className="m-0 rounded-control border border-line bg-raised p-3 text-sm">
            {lak ? (
              <>
                {t(lak.label === "pays" ? "issues.sponsorPays" : "issues.refundToSponsor")}:{" "}
                <span className="num font-semibold">{formatLAK(lak.lak)}</span>
              </>
            ) : (
              t("issues.secondPerson")
            )}
          </p>
          <Label>
            {t("common.reason", { n: settings.min_reason_len })}
            <Textarea {...register("reason")} aria-invalid={!!formState.errors.reason} />
          </Label>
          {Object.keys(formState.errors).length > 0 && (
            <p className="m-0 text-sm text-red">{t("issues.invalid", { max: formatPoints(settings.issue_max_amount) })}</p>
          )}
          {serverError && (
            <p role="alert" className="m-0 text-sm text-red">
              {serverError}
            </p>
          )}
          <div className="flex justify-end gap-2 border-t border-line pt-4">
            <Button onClick={close}>{t("common.cancel")}</Button>
            <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
              {t("adj.sendForApproval")}
            </Button>
          </div>
        </form>
      </Sheet>
    </>
  );
}
