import type { UseQueryResult } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import type { ReactNode } from "react";
import { useI18n } from "../lib/i18n";
import { describeQueryError } from "./queryError";
import { Button } from "./ui/button";

// One loading / error / stale treatment for every screen (spec §7): a skeleton shaped like the
// content, then the content; on error, an inline message with Retry, and any data we already have
// stays on screen marked stale rather than disappearing.
export function QueryState<T>({
  query,
  skeleton,
  children,
}: {
  query: UseQueryResult<T>;
  skeleton: ReactNode;
  children: (data: T, stale: boolean) => ReactNode;
}) {
  const { t } = useI18n();
  if (query.isPending) return <>{skeleton}</>;
  // A failed later page of an infinite list: the first page is fine, and the list itself says what
  // didn't load (with its own retry), so no page-wide "can't reach" banner.
  const olderOnly = "isFetchNextPageError" in query && query.isFetchNextPageError === true;
  const why = query.isError && !olderOnly ? describeQueryError(query.error) : null;
  const error = why && (
    <div
      role="alert"
      className="flex flex-wrap items-center gap-3 rounded-card border border-red/30 bg-red-bg px-4 py-3 text-sm text-red"
    >
      <span className="flex-1 font-semibold">
        {why.message ?? t("query.error")} {query.data !== undefined && t("query.stale")}
      </span>
      {why.retry && (
        <Button size="sm" onClick={() => query.refetch()} disabled={query.isFetching}>
          <RefreshCw aria-hidden className={query.isFetching ? "motion-safe:animate-spin" : undefined} />
          {t("query.retry")}
        </Button>
      )}
    </div>
  );
  if (query.data === undefined) return <>{error}</>;
  return (
    <>
      {error}
      {children(query.data, query.isError)}
    </>
  );
}
