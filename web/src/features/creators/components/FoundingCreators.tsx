import { ExternalLink } from "lucide-react";
import { Button, buttonClass } from "../../../components/ui/button";
import { GuaranteeLifetime, useGuaranteeColumns } from "../../guarantee/components/FoundingGuarantee";
import type { Summary } from "../../guarantee/guarantee";
import type { Creator } from "../api";
import { FOUNDING_CAP, inviteHref } from "../founding";
import { useCreatorsI18n as useI18n } from "../i18n";
import { CreatorTable } from "./CreatorTable";

// Invite opens identity's invite flow in a new tab; without its URL the button is disabled and says why.
export function InviteButton({ url }: { url: string | undefined }) {
  const { t } = useI18n();
  const href = inviteHref(url);
  if (href) {
    return (
      <a href={href} target="_blank" rel="noopener noreferrer" className={buttonClass({ variant: "primary" })}>
        {t("founding.invite")}
        <ExternalLink aria-hidden />
      </a>
    );
  }
  return (
    <div className="flex flex-col items-end gap-1">
      <Button variant="primary" disabled aria-describedby="founding-invite-off">
        {t("founding.invite")}
      </Button>
      <p id="founding-invite-off" className="max-w-xs text-right text-sm text-muted">
        {t("founding.inviteOff")}
      </p>
    </div>
  );
}

// "3 of 10": today's Founding Creators against the cap.
export function FoundingCount({ n }: { n: number }) {
  const { t } = useI18n();
  return <p className="num text-lg font-semibold">{t("founding.count", { n, cap: FOUNDING_CAP })}</p>;
}

// guarantee: intent 0044 req. 3's summary; its columns and totals are shown once it has loaded.
export function FoundingCreators({
  rows,
  inviteUrl,
  guarantee,
}: {
  rows: Creator[];
  inviteUrl: string | undefined;
  guarantee?: Summary;
}) {
  const { t } = useI18n();
  const columns = useGuaranteeColumns(guarantee);
  return (
    <>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <FoundingCount n={rows.length} />
        <InviteButton url={inviteUrl} />
      </div>
      {guarantee && <GuaranteeLifetime s={guarantee} />}
      {rows.length === 0 ? (
        <p className="text-muted">{t("founding.empty")}</p>
      ) : (
        <CreatorTable rows={rows} extra={guarantee ? columns : []} />
      )}
    </>
  );
}
