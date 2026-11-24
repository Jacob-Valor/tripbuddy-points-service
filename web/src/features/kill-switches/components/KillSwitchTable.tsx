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
import { useAuth } from "../../auth/SessionProvider";
import { can } from "../../auth/session";
import { type KillSwitch, useKillSwitches, useSetKillSwitch } from "../api";

const col = createColumnHelper<typeof features, KillSwitch>();

// Target of the confirm dialog: an existing switch, or a new key typed in the dialog (key "").
type Target = { key: string; off: boolean };

export function KillSwitchTable() {
  const { t } = useI18n();
  const { session } = useAuth();
  const mayChange = can(session, "bp.kill_switch");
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
            onClick={() => setTarget({ key: sw.key, off: !sw.off })}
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

  const action = target?.off ? t("ks.turnOff") : t("ks.turnOn");
  const isNew = target?.key === "";
  return (
    <div className="grid gap-4">
      <QueryState query={list} skeleton={<Skeleton className="h-64 w-full rounded-card" />}>
        {(rows) => <DataTable label={t("nav.killSwitches")} columns={columns} data={rows} />}
      </QueryState>
      {mayChange && (
        <div>
          <Button onClick={() => setTarget({ key: "", off: true })}>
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
          title={isNew ? t("ks.anotherKey") : t("ks.confirmTitle", { action, key: target.key })}
          danger={target.off}
          confirmLabel={action}
          summary={
            <span className="flex flex-wrap items-center gap-2">
              {!isNew && <span className="mono font-semibold">{target.key}</span>}
              <Pill tone={target.off ? "ok" : "bad"}>{state(!target.off)}</Pill>
              <span aria-hidden>→</span>
              <Pill tone={target.off ? "bad" : "ok"}>{state(target.off)}</Pill>
            </span>
          }
          extra={
            isNew && (
              <Label>
                {t("ks.newKey")}
                <Input className="mono" autoComplete="off" value={newKey} onChange={(e) => setNewKey(e.target.value)} />
              </Label>
            )
          }
          onConfirm={async (reason) => {
            const key = isNew ? newKey.trim() : target.key;
            if (!key) throw new Error(t("ks.keyRequired"));
            const sw = await set.mutateAsync({ key, off: target.off, reason });
            toast.success(t("ks.done", { key: sw.key, state: state(sw.off) }));
            setNewKey("");
          }}
        />
      )}
    </div>
  );
}
