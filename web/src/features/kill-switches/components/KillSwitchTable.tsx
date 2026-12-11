import { createColumnHelper } from "@tanstack/react-table";
import { Power } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { DataTable, type features } from "../../../components/DataTable";
import { QueryState } from "../../../components/QueryState";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import { cn } from "../../../lib/cn";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { useCan } from "../../auth/SessionProvider";
import { type KillSwitch, useKillSwitches, useSetKillSwitch } from "../api";

const col = createColumnHelper<typeof features, KillSwitch>();

// Target of the confirm dialog: an existing switch, or a new key typed in the dialog (always turned off).
type Target = { kind: "switch"; key: string; off: boolean } | { kind: "new" };

export function KillSwitchTable() {
  const { t } = useI18n();
  const mayChange = useCan("bp.kill_switch");
  const list = useKillSwitches();
  const set = useSetKillSwitch();
  const [target, setTarget] = useState<Target | null>(null);
  const [newKey, setNewKey] = useState("");

  const state = (off: boolean) => (off ? t("ks.off") : t("ks.on"));
  const columns = [
    col.accessor("key", { header: t("ks.key"), cell: (c) => <span className="mono font-semibold">{c.getValue()}</span> }),
    col.accessor("off", {
      header: t("ks.state"),
      cell: (c) => {
        const sw = c.row.original;
        if (!mayChange) return <Pill tone={sw.off ? "bad" : "ok"}>{state(sw.off)}</Pill>;
        return (
          <button
            type="button"
            role="switch"
            aria-checked={!sw.off}
            aria-label={t("ks.toggle", { key: sw.key, state: state(sw.off) })}
            onClick={() => setTarget({ kind: "switch", key: sw.key, off: !sw.off })}
            className="group inline-flex min-h-7 items-center gap-2 text-sm font-semibold"
          >
            <span aria-hidden className={cn("relative h-6 w-10 rounded-pill", sw.off ? "bg-red" : "bg-green")}>
              <span
                className={cn(
                  "absolute top-0.5 left-0 size-5 rounded-pill bg-surface shadow-card transition-transform duration-200 ease-out motion-reduce:transition-none",
                  sw.off ? "translate-x-0.5" : "translate-x-[18px]",
                )}
              />
            </span>
            <span className={sw.off ? "text-red" : "text-green"}>{state(sw.off)}</span>
          </button>
        );
      },
    }),
    col.accessor("reason", { header: t("ks.reason"), cell: (c) => c.getValue() || "—" }),
    col.accessor("changed_by", { header: t("ks.changedBy"), cell: (c) => <span className="text-ink-2">{c.getValue()}</span> }),
    col.accessor("changed_at", {
      header: t("ks.changedAt"),
      cell: (c) => <span className="whitespace-nowrap">{formatVientiane(c.getValue())}</span>,
    }),
  ];

  const off = target?.kind === "switch" ? target.off : true;
  const action = off ? t("ks.turnOff") : t("ks.turnOn");
  return (
    <div className="grid gap-4">
      <QueryState query={list} skeleton={<Skeleton className="h-64 w-full rounded-card" />}>
        {(rows) => <DataTable label={t("nav.killSwitches")} columns={columns} data={rows} rowId={(s) => s.key} />}
      </QueryState>
      {mayChange && (
        <div>
          <Button onClick={() => setTarget({ kind: "new" })}>
            <Power aria-hidden />
            {t("ks.anotherKey")}
          </Button>
        </div>
      )}
      {target && (
        <ReasonDialog
          open
          onOpenChange={(o) => {
            if (o) return;
            setTarget(null);
            setNewKey("");
          }}
          title={target.kind === "new" ? t("ks.anotherKey") : t("ks.confirmTitle", { action, key: target.key })}
          danger={off}
          confirmLabel={action}
          summary={
            <span className="flex flex-wrap items-center gap-2">
              {target.kind === "switch" && <span className="mono font-semibold">{target.key}</span>}
              <Pill tone={off ? "ok" : "bad"}>{state(!off)}</Pill>
              <span aria-hidden>→</span>
              <Pill tone={off ? "bad" : "ok"}>{state(off)}</Pill>
            </span>
          }
          extra={
            target.kind === "new" && (
              <Label>
                {t("ks.newKey")}
                <Input className="mono" autoComplete="off" value={newKey} onChange={(e) => setNewKey(e.target.value)} />
              </Label>
            )
          }
          checkExtra={() => (target.kind === "new" && !newKey.trim() ? t("ks.keyRequired") : null)}
          onConfirm={async (reason) => {
            const key = target.kind === "new" ? newKey.trim() : target.key;
            const sw = await set.mutateAsync({ key, off, reason });
            toast.success(t("ks.done", { key: sw.key, state: state(sw.off) }));
            setNewKey("");
          }}
        />
      )}
    </div>
  );
}
