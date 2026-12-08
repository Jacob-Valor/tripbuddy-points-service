import { Pill } from "../../../components/ui/pill";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import type { IssueKind, IssueStatus } from "../api";
import { ISSUE_TONES } from "../status";

export function KindBadge({ kind }: { kind: IssueKind }) {
  const { t } = useI18n();
  return (
    <Pill tone="neutral" dot={false}>
      {t(`issues.kind.${kind}`)}
    </Pill>
  );
}

export function IssueStatusBadge({ status }: { status: IssueStatus }) {
  const { t } = useI18n();
  return <Pill tone={ISSUE_TONES[status]}>{t(`adj.status.${status}`)}</Pill>;
}
