import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { Search } from "lucide-react";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Skeleton } from "../../../components/ui/skeleton";
import { useReviews } from "../../../features/reviews/api";
import { ReviewSheet } from "../../../features/reviews/components/ReviewSheet";
import { ReviewTable } from "../../../features/reviews/components/ReviewTable";
import { useReviewsI18n as useI18n } from "../../../features/reviews/i18n";
import { filterReviews, LIST_LIMIT } from "../../../features/reviews/status";
import { reviewQueueValues } from "../../../lib/api/generated/admin";

// The ring is on the wrapping label (focus-within), around the icon and the field together.
const filterField = "h-full min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted"; // design-qa: allow FOCUS_REMOVED

export const Route = createLazyFileRoute("/_staff/reviews/")({ component: Reviews });

// The review queue (intent 0050): flagged reviews wait unpaid for a decision; spot-check items were
// paid and are checked afterwards. The open review is in the URL, so a link to it can be shared.
function Reviews() {
  const { t } = useI18n();
  const { kind, review } = Route.useSearch();
  const navigate = useNavigate({ from: "/reviews/" });
  const [text, setText] = useState("");
  const list = useReviews(kind);
  return (
    <>
      <PageHeader title={t("nav.reviews")} subtitle={t("rev.subtitle")} />
      <div className="flex flex-wrap items-center justify-between gap-3">
        <nav aria-label={t("rev.queue")} className="flex flex-wrap gap-1 rounded-control bg-hover p-0.5">
          {[undefined, ...reviewQueueValues].map((k) => (
            <button
              key={k ?? "all"}
              type="button"
              aria-pressed={kind === k}
              onClick={() => navigate({ search: { kind: k } })}
              className="inline-flex h-8 items-center gap-2 rounded-nested px-3 text-sm text-ink-2 hover:text-ink aria-pressed:bg-surface aria-pressed:font-semibold aria-pressed:text-ink aria-pressed:shadow-card"
            >
              {k ? t(`rev.queue.${k}`) : t("adj.all")}
            </button>
          ))}
        </nav>
        <label className="flex h-9 w-full max-w-xs items-center gap-2 rounded-control border border-line-strong bg-surface px-3 focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-accent [&_svg]:size-4">
          <Search aria-hidden className="shrink-0 text-muted" />
          <span className="sr-only">{t("rev.filter")}</span>
          <input
            type="search"
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={t("rev.filter")}
            className={filterField}
          />
        </label>
      </div>
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => (
          <div className="grid gap-2">
            <ReviewTable
              rows={filterReviews(rows, text)}
              loading={false}
              onOpen={(id) => navigate({ search: { kind, review: id } })}
            />
            {rows.length >= LIST_LIMIT && <p className="m-0 text-sm text-muted">{t("rev.capped", { n: LIST_LIMIT })}</p>}
          </div>
        )}
      </QueryState>
      <ReviewSheet id={review} onClose={() => navigate({ search: { kind } })} />
    </>
  );
}
