import { useNavigate } from "@tanstack/react-router";
import { Plus } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import { Button } from "../../../components/ui/button";
import { Sheet } from "../../../components/ui/dialog";
import { Input, Label, Select, Textarea } from "../../../components/ui/input";
import { errorText } from "../../../lib/api/errors";
import { type DisputeChannel, useOpenDispute } from "../api";
import { CHANNELS, lastClosedMonth, parseLak, receivedAt } from "../disputes";
import { useDisputesI18n as useI18n } from "../i18n";

// Req. 2 and 15: staff record what the creator sent; the month starts at the last closed month.
export function RecordDisputeDialog() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const create = useOpenDispute();
  const [open, setOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const empty = () => ({
    user_id: "",
    period_month: lastClosedMonth(new Date()),
    channel: "whatsapp" as DisputeChannel,
    received: "",
    summary: "",
    claimed: "",
  });
  const [f, setF] = useState(empty);
  const set = (k: keyof ReturnType<typeof empty>) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    const at = receivedAt(f.received);
    const claimed = f.claimed.trim() === "" ? undefined : parseLak(f.claimed);
    const summary = f.summary.trim();
    if (
      !f.user_id.trim() ||
      !/^\d{4}-\d{2}$/.test(f.period_month) ||
      !at ||
      summary.length < 5 ||
      summary.length > 1000 ||
      claimed === null ||
      (claimed ?? 0) < 0
    ) {
      setError(t("disp.invalid"));
      return;
    }
    try {
      const d = await create.mutateAsync({
        user_id: f.user_id.trim(),
        period_month: f.period_month,
        channel: f.channel,
        received_at: at,
        summary,
        claimed_lak: claimed,
      });
      toast.success(t("disp.recorded"));
      setF(empty());
      setOpen(false);
      navigate({ to: "/creator-disputes/$disputeId", params: { disputeId: d.id } });
    } catch (err) {
      setError(errorText(err, t));
    }
  };

  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        <Plus aria-hidden />
        {t("disp.record")}
      </Button>
      <Sheet open={open} onOpenChange={setOpen} title={t("disp.record")} description={t("disp.recordHelp")}>
        <form onSubmit={submit} className="grid gap-5">
          <Label>
            {t("disp.creator")}
            <Input className="mono" value={f.user_id} onChange={set("user_id")} />
          </Label>
          <Label>
            {t("disp.month")}
            <Input type="month" value={f.period_month} onChange={set("period_month")} />
          </Label>
          <Label>
            {t("disp.channel")}
            <Select value={f.channel} onChange={set("channel")}>
              {(Object.keys(CHANNELS) as DisputeChannel[]).map((c) => (
                <option key={c} value={c}>
                  {t(`disp.channel.${c}`)}
                </option>
              ))}
            </Select>
          </Label>
          <Label>
            {t("disp.received")}
            <Input type="datetime-local" value={f.received} onChange={set("received")} />
          </Label>
          <Label>
            {t("disp.summary")}
            <Textarea value={f.summary} onChange={set("summary")} maxLength={1000} />
          </Label>
          <Label>
            {t("disp.claimed")}
            <Input inputMode="numeric" className="num" value={f.claimed} onChange={set("claimed")} />
          </Label>
          {error && (
            <p role="alert" className="m-0 text-sm text-red">
              {error}
            </p>
          )}
          <div className="flex justify-end gap-2 border-t border-line pt-4">
            <Button onClick={() => setOpen(false)}>{t("common.cancel")}</Button>
            <Button type="submit" variant="primary" disabled={create.isPending}>
              {t("disp.record")}
            </Button>
          </div>
        </form>
      </Sheet>
    </>
  );
}
