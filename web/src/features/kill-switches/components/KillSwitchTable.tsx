import { createColumnHelper } from "@tanstack/react-table";
import { useState } from "react";
import { toast } from "sonner";
import { DataTable, type features } from "../../../components/DataTable";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { RequirePermission } from "../../../components/RequirePermission";
import { Badge } from "../../../components/ui/badge";
import { Button } from "../../../components/ui/button";
import { Input } from "../../../components/ui/input";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { type KillSwitch, useKillSwitches, useSetKillSwitch } from "../api";

const col = createColumnHelper<typeof features, KillSwitch>();

export function KillSwitchTable() {
  const { t } = useI18n();
  const list = useKillSwitches();
  const set = useSetKillSwitch();
  const [target, setTarget] = useState<{ key: string; off: boolean } | null>(null);
  const [newKey, setNewKey] = useState("");

  const columns = [
    col.accessor("key", { header: t("ks.key"), cell: (c) => <code>{c.getValue()}</code> }),
    col.accessor("off", {
      header: t("ks.state"),
      cell: (c) => (c.getValue() ? <Badge tone="danger">{t("ks.off")}</Badge> : <Badge tone="ok">{t("ks.on")}</Badge>),
    }),
    col.accessor("reason", { header: t("ks.reason") }),
    col.accessor("changed_by", { header: t("ks.changedBy") }),
    col.accessor("changed_at", { header: t("ks.changedAt"), cell: (c) => formatVientiane(c.getValue()) }),
    col.display({
      id: "action",
      header: "",
      cell: (c) => (
        <RequirePermission perm="bp.kill_switch">
          <Button
            variant={c.row.original.off ? "outline" : "danger"}
            onClick={() => setTarget({ key: c.row.original.key, off: !c.row.original.off })}
          >
            {c.row.original.off ? t("ks.turnOn") : t("ks.turnOff")}
          </Button>
        </RequirePermission>
      ),
    }),
  ];

  const action = target?.off ? t("ks.turnOff") : t("ks.turnOn");
  return (
    <div className="grid gap-4">
      <DataTable label={t("nav.killSwitches")} columns={columns} data={list.data} loading={list.isPending} />
      <RequirePermission perm="bp.kill_switch">
        <form
          className="flex max-w-xl gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (newKey.trim()) setTarget({ key: newKey.trim(), off: true });
          }}
        >
          <Input
            aria-label={t("ks.newKey")}
            placeholder={t("ks.newKey")}
            value={newKey}
            onChange={(e) => setNewKey(e.target.value)}
          />
          <Button type="submit" variant="danger">
            {t("ks.turnOff")}
          </Button>
        </form>
      </RequirePermission>
      {target && (
        <ReasonDialog
          open
          onOpenChange={(o) => !o && setTarget(null)}
          title={t("ks.confirmTitle", { action, key: target.key })}
          danger={target.off}
          confirmLabel={action}
          summary={
            <span>
              <code>{target.key}</code>: {target.off ? `${t("ks.on")} → ${t("ks.off")}` : `${t("ks.off")} → ${t("ks.on")}`}
            </span>
          }
          onConfirm={async (reason) => {
            const sw = await set.mutateAsync({ key: target.key, off: target.off, reason });
            toast.success(t("ks.done", { key: sw.key, state: sw.off ? t("ks.off") : t("ks.on") }));
            setNewKey("");
          }}
        />
      )}
    </div>
  );
}
