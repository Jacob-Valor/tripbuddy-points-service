import { usePendingAdjustments } from "../../features/adjustments/api";
import { LIST_LIMIT } from "../../features/adjustments/status";
import { useOpenAlerts } from "../../features/alerts/api";
import { useCan } from "../../features/auth/SessionProvider";
import { useKillSwitches } from "../../features/kill-switches/api";
import { isOffIncident } from "../../features/kill-switches/incident";
import type { NavCount } from "./nav";
import type { CountState } from "./status";

type Query = { isSuccess: boolean; isError: boolean; dataUpdatedAt: number };

// A count is known only once its query succeeded; a failed refetch marks it unknown again.
const countOf = (q: Query, n: number, cap = Number.POSITIVE_INFINITY): CountState => ({
  n: q.isSuccess ? n : undefined,
  failed: q.isError,
  at: q.dataUpdatedAt,
  capped: n >= cap,
});

// The three numbers staff watch (open alerts, requests waiting for a second person, switches off),
// derived once for the sidebar, the top bar's bell and the overview tiles, so they always agree.
// Only sessions that may read ask the server.
export function useNavCounts(): Record<NavCount, CountState> {
  const reads = useCan("bp.read");
  const alerts = useOpenAlerts({ enabled: reads });
  const pending = usePendingAdjustments({ enabled: reads });
  const switches = useKillSwitches({ enabled: reads });
  return {
    alerts: countOf(alerts, alerts.data?.length ?? 0),
    pending: countOf(pending, pending.data?.length ?? 0, LIST_LIMIT),
    off: countOf(switches, switches.data?.filter(isOffIncident).length ?? 0),
  };
}
