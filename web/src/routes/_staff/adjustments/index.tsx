import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Search } from "lucide-react";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Skeleton } from "../../../components/ui/skeleton";
import { useAdjustments } from "../../../features/adjustments/api";
import { AdjustmentTable } from "../../../features/adjustments/components/AdjustmentTable";
import { NewAdjustmentDialog } from "../../../features/adjustments/components/NewAdjustmentDialog";
import { type AdjustmentStatus, countByStatus, filterAdjustments, STATUSES } from "../../../features/adjustments/status";
import { cn } from "../../../lib/cn";
import { useI18n } from "../../../lib/i18n";

// The ring is on the wrapping label (focus-within), around the icon and the field together.
const filterField = "h-full min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted"; // design-qa: allow FOCUS_REMOVED

export const Route = createFileRoute("/_staff/adjustments/")({
  validateSearch: (s: Record<string, unknown>): { status?: AdjustmentStatus } => ({
    status: STATUSES.find((x) => x === s.status),
  }),
  component: Adjustments,
});

function Adjustments() {
  const { t } = useI18n();
  const { status } = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  const [text, setText] = useState("");
  // One list for every tab: the tabs show counts, so they filter what is loaded (spec §8).
  const list = useAdjustments();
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
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => {
          const n = countByStatus(rows);
          return (
            <div className="grid gap-4">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <nav aria-label={t("ks.state")} className="flex flex-wrap gap-1 rounded-control bg-hover p-0.5">
                  {[undefined, ...STATUSES].map((s) => (
                    <button
                      key={s ?? "all"}
                      type="button"
                      aria-pressed={status === s}
                      onClick={() => navigate({ search: { status: s } })}
                      className="inline-flex h-8 items-center gap-2 rounded-nested px-3 text-sm text-ink-2 hover:text-ink aria-pressed:bg-surface aria-pressed:font-semibold aria-pressed:text-ink aria-pressed:shadow-card"
                    >
                      {s ? t(`adj.status.${s}`) : t("adj.all")}
                      <span
                        className={cn(
                          "num rounded-pill px-1.5 text-xs",
                          s === "pending" && n.pending > 0 ? "bg-orange-bg text-orange" : "text-muted",
                        )}
                      >
                        {n[s ?? "all"]}
                      </span>
                    </button>
                  ))}
                </nav>
                <label className="flex h-9 w-full max-w-xs items-center gap-2 rounded-control border border-line-strong bg-surface px-3 focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-accent [&_svg]:size-4">
                  <Search aria-hidden className="shrink-0 text-muted" />
                  <span className="sr-only">{t("adj.filter")}</span>
                  <input
                    type="search"
                    value={text}
                    onChange={(e) => setText(e.target.value)}
                    placeholder={t("adj.filter")}
                    className={filterField}
                  />
                </label>
              </div>
              <AdjustmentTable rows={filterAdjustments(rows, { status, text })} loading={false} />
            </div>
          );
        }}
      </QueryState>
    </>
  );
}
