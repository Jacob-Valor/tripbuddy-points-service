import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Search, X } from "lucide-react";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Skeleton } from "../../../components/ui/skeleton";
import { type AdjustmentStatus, useAdjustments, usePendingAdjustments } from "../../../features/adjustments/api";
import { AdjustmentTable } from "../../../features/adjustments/components/AdjustmentTable";
import { NewAdjustmentDialog } from "../../../features/adjustments/components/NewAdjustmentDialog";
import { filterAdjustments, LIST_LIMIT } from "../../../features/adjustments/status";
import { adjustmentStatusValues } from "../../../lib/api/generated/admin";
import { useI18n } from "../../../lib/i18n";

// The ring is on the wrapping label (focus-within), around the icon and the field together.
const filterField = "h-full min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted"; // design-qa: allow FOCUS_REMOVED

export const Route = createFileRoute("/_staff/adjustments/")({
  validateSearch: (s: Record<string, unknown>): { status?: AdjustmentStatus; user?: string } => ({
    status: adjustmentStatusValues.find((x) => x === s.status),
    user: typeof s.user === "string" && s.user.trim() ? s.user.trim() : undefined,
  }),
  component: Adjustments,
});

function Adjustments() {
  const { t } = useI18n();
  const { status, user } = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  const [text, setText] = useState("");
  // The tab is the server's status filter; only Pending shows a count, from the same query as the
  // sidebar badge. Other totals would be capped at the page size and read as facts.
  const list = useAdjustments(status, user);
  const pending = usePendingAdjustments();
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
      <div className="flex flex-wrap items-center justify-between gap-3">
        <nav aria-label={t("ks.state")} className="flex flex-wrap gap-1 rounded-control bg-hover p-0.5">
          {[undefined, ...adjustmentStatusValues].map((s) => (
            <button
              key={s ?? "all"}
              type="button"
              aria-pressed={status === s}
              onClick={() => navigate({ search: { status: s, user } })}
              className="inline-flex h-8 items-center gap-2 rounded-nested px-3 text-sm text-ink-2 hover:text-ink aria-pressed:bg-surface aria-pressed:font-semibold aria-pressed:text-ink aria-pressed:shadow-card"
            >
              {s ? t(`adj.status.${s}`) : t("adj.all")}
              {s === "pending" && !user && (pending.data?.length ?? 0) > 0 && (
                <span className="num rounded-pill bg-orange-bg px-1.5 text-xs text-orange">{pending.data?.length}</span>
              )}
            </button>
          ))}
        </nav>
        {user && (
          <span className="inline-flex h-8 items-center gap-1 rounded-pill border border-line-strong bg-surface pr-1 pl-3 text-sm">
            {t("adj.member")} <span className="mono">{user}</span>
            <button
              type="button"
              aria-label={t("adj.clearMember")}
              onClick={() => navigate({ search: { status } })}
              className="grid size-6 place-items-center rounded-pill text-muted hover:bg-hover hover:text-ink [&_svg]:size-3.5"
            >
              <X aria-hidden />
            </button>
          </span>
        )}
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
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => (
          <div className="grid gap-2">
            <AdjustmentTable rows={filterAdjustments(rows, text)} loading={false} />
            {rows.length >= LIST_LIMIT && <p className="m-0 text-sm text-muted">{t("adj.capped", { n: LIST_LIMIT })}</p>}
          </div>
        )}
      </QueryState>
    </>
  );
}
