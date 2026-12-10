import { Pill } from "../../../components/ui/pill";
import { usePayoutsI18n as useI18n } from "../i18n";
import { BATCH_TONES, type BatchStatus, LINE_TONES, type Line, lineFlags } from "../payouts";

export function BatchStatusPill({ status }: { status: BatchStatus }) {
  const { t } = useI18n();
  return <Pill tone={BATCH_TONES[status]}>{t(`pay.status.${status}`)}</Pill>;
}

export function LineStatusPill({ line }: { line: Pick<Line, "status" | "cancel_cause"> }) {
  const { t } = useI18n();
  return (
    <Pill tone={LINE_TONES[line.status]}>
      {t(`pay.line.${line.status}`)}
      {line.cancel_cause && ` · ${t(`pay.cause.${line.cancel_cause}`)}`}
    </Pill>
  );
}

export function LineFlags({ line }: { line: Line }) {
  const { t } = useI18n();
  return (
    <span className="flex flex-wrap gap-1">
      {lineFlags(line).map((f) => (
        <Pill key={f} tone="warn" dot={false}>
          {t(`pay.flag.${f}`)}
        </Pill>
      ))}
    </span>
  );
}
