import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { RequirePermission } from "../../../components/RequirePermission";
import { Button } from "../../../components/ui/button";
import { useAdjustments } from "../../../features/adjustments/api";
import { AdjustmentTable } from "../../../features/adjustments/components/AdjustmentTable";
import { NewAdjustmentDialog } from "../../../features/adjustments/components/NewAdjustmentDialog";
import { useI18n } from "../../../lib/i18n";

const statuses = ["pending", "approved", "rejected"] as const;
type Status = (typeof statuses)[number];

export const Route = createFileRoute("/_staff/adjustments/")({
  validateSearch: (s: Record<string, unknown>): { status?: Status } => ({
    status: statuses.find((x) => x === s.status),
  }),
  component: Adjustments,
});

function Adjustments() {
  const { t } = useI18n();
  const { status } = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  const list = useAdjustments(status);
  return (
    <>
      <PageHeader
        title={t("nav.adjustments")}
        actions={
          <RequirePermission perm="bp.adjust">
            <NewAdjustmentDialog />
          </RequirePermission>
        }
      />
      <fieldset className="mb-3 flex gap-1" aria-label={t("ks.state")}>
        {[undefined, ...statuses].map((s) => (
          <Button
            key={s ?? "all"}
            variant={status === s ? "primary" : "ghost"}
            onClick={() => navigate({ search: { status: s } })}
          >
            {s ? t(`adj.status.${s}`) : t("adj.all")}
          </Button>
        ))}
      </fieldset>
      <AdjustmentTable rows={list.data} loading={list.isPending} />
    </>
  );
}
