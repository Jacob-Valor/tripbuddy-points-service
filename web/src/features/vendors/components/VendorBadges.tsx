import { Pill, type Tone } from "../../../components/ui/pill";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import type { Stage, VendorDispute, VendorPaymentStatus } from "../vendors";

const paymentTone: Record<VendorPaymentStatus, Tone> = {
  pending: "warn",
  approved: "ok",
  rejected: "neutral",
  expired: "neutral",
  withdrawn: "neutral",
};

export function PaymentStatusBadge({ status }: { status: VendorPaymentStatus }) {
  const { t } = useI18n();
  return <Pill tone={paymentTone[status]}>{t(`vendors.status.${status}`)}</Pill>;
}

export function DisputeStatusBadge({ d }: { d: VendorDispute }) {
  const { t } = useI18n();
  return (
    <span className="inline-flex gap-1">
      <Pill tone={d.status === "open" ? "warn" : "neutral"}>{t(`vendors.status.${d.status}`)}</Pill>
      {d.late && <Pill tone="bad">{t("vendors.late")}</Pill>}
    </span>
  );
}

const stageTone: Record<Stage, Tone> = { not_ready: "neutral", disputes: "warn", to_pay: "warn", overdue: "bad", settled: "ok" };

export function StageBadge({ stage }: { stage: Stage }) {
  const { t } = useI18n();
  return <Pill tone={stageTone[stage]}>{t(`vendors.stage.${stage}`)}</Pill>;
}
