import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { CopyButton } from "../../../components/CopyButton";
import { Points } from "../../../components/MoneyCell";
import { QueryState } from "../../../components/QueryState";
import { Sheet } from "../../../components/ui/dialog";
import { Skeleton } from "../../../components/ui/skeleton";
import { formatVientiane } from "../../../lib/dates";
import { type Review, useReview } from "../api";
import { useReviewsI18n as useI18n } from "../i18n";
import { dueRule } from "../status";
import { DecisionButtons } from "./DecisionButtons";
import { DueAt, QueueBadge, StatusBadge } from "./StatusBadge";

// One review beside the queue. Points never sees the text, photos or videos (only their hashes), so
// staff read the review itself in the TripBuddy admin by its id, then decide here.
export function ReviewSheet({ id, onClose }: { id: string | undefined; onClose: () => void }) {
  const { t } = useI18n();
  const q = useReview(id);
  return (
    <Sheet open={!!id} onOpenChange={(o) => !o && onClose()} title={t("rev.detail")} description={t("rev.contentElsewhere")}>
      <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(r) => (
          <div className="grid gap-5">
            <div className="flex flex-wrap items-center gap-2">
              <StatusBadge status={r.status} />
              {r.queue && <QueueBadge queue={r.queue} />}
            </div>
            <dl className="m-0 grid gap-x-6 gap-y-3 sm:grid-cols-[9rem_minmax(0,1fr)]">
              <Fact k={t("rev.reviewId")}>
                <span className="inline-flex items-center gap-1">
                  <span className="mono [overflow-wrap:anywhere]">{r.review_id}</span>
                  <CopyButton value={r.review_id} label={t("rev.reviewId")} />
                </span>
              </Fact>
              <Fact k={t("adj.user")}>
                <Link
                  to="/wallets/$userId"
                  params={{ userId: r.user_id }}
                  className="mono [overflow-wrap:anywhere] underline underline-offset-4"
                >
                  {r.user_id}
                </Link>
              </Fact>
              <Fact k={t("rev.place")}>{r.place_id ? <span className="mono">{r.place_id}</span> : "—"}</Fact>
              <Fact k={t("rev.vendor")}>{r.vendor_id ? <span className="mono">{r.vendor_id}</span> : "—"}</Fact>
              <Fact k={t("rev.writtenAt")}>
                {formatVientiane(r.written_at)} ({r.action_day})
              </Fact>
              {r.queued_at && <Fact k={t("rev.queuedAt")}>{formatVientiane(r.queued_at)}</Fact>}
              {r.due_at && <DueFact r={r} />}
              <Fact k={t("rev.flags")}>{r.flags.length ? r.flags.map((f) => t(`rev.flag.${f}`)).join(", ") : "—"}</Fact>
              <Fact k={t("rev.stars")}>
                <span className="num">{r.stars}★</span>
              </Fact>
              <Fact k={t("rev.content")}>
                {t("rev.contentFacts", { chars: r.text_length, photos: r.photo_count, videos: r.video_count })}
              </Fact>
              <Fact k={t("rev.visited")}>{r.visited ? t("adj.yes") : t("adj.no")}</Fact>
              <Fact k={t("rev.worth")}>
                <Points value={r.points} /> {t("common.points")}
              </Fact>
              <Fact k={t("rev.paid")}>
                <Points value={r.paid} />
                {r.taken_back !== 0 && (
                  <>
                    {" · "}
                    {t("rev.takenBack")} <Points value={r.taken_back} signed />
                  </>
                )}
                {r.written_off > 0 && (
                  <>
                    {" · "}
                    {t("rev.writtenOff")} <Points value={r.written_off} />
                  </>
                )}
              </Fact>
              <Fact k={t("rev.outcome")}>
                <span className="mono">{r.outcome}</span>
              </Fact>
              <Fact k={t("adj.entry")}>{r.entry_id ? <span className="mono">#{r.entry_id}</span> : "—"}</Fact>
              {r.decided_by && (
                <>
                  <Fact k={t("adj.decidedBy")}>
                    {r.decided_by} · {formatVientiane(r.decided_at ?? "")}
                  </Fact>
                  <Fact k={t("adj.decisionReason")}>{r.decision_reason || "—"}</Fact>
                </>
              )}
            </dl>
            <div className="flex justify-end border-t border-line pt-4">
              <DecisionButtons r={r} />
            </div>
          </div>
        )}
      </QueryState>
    </Sheet>
  );
}

// When the item is due, overdue or not, and the rule that set the time.
function DueFact({ r }: { r: Review }) {
  const { t } = useI18n();
  const rule = dueRule(r);
  return (
    <Fact k={t("rev.dueAt")}>
      <DueAt r={r} />
      {rule && <span className="mt-1 block text-sm text-muted">{t(rule)}</span>}
    </Fact>
  );
}

function Fact({ k, children }: { k: string; children: ReactNode }) {
  return (
    <div className="contents">
      <dt className="text-sm text-muted">{k}</dt>
      <dd className="m-0 text-base">{children}</dd>
    </div>
  );
}
