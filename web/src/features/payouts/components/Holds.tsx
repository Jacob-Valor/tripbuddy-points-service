import { createColumnHelper } from "@tanstack/react-table";
import { useState } from "react";
import { toast } from "sonner";
import { DataTable, type features } from "../../../components/DataTable";
import { ReasonDialog } from "../../../components/ReasonDialog";
import { Button } from "../../../components/ui/button";
import { Card, CardTitle } from "../../../components/ui/card";
import { Input, Label } from "../../../components/ui/input";
import { Pill } from "../../../components/ui/pill";
import { Segmented } from "../../../components/ui/segmented";
import { formatVientiane, laoDay } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { usePlaceHold, useReleaseHold } from "../api";
import { usePayoutsI18n as useI18n } from "../i18n";
import { type HeldList, type Hold, type HoldOutcome, releaseBody } from "../payouts";
import { useViewer } from "./viewer";

const col = createColumnHelper<typeof features, Hold>();
type Waiting = HeldList["waiting"]["creators"][number];
const wcol = createColumnHelper<typeof features, Waiting>();

// Screen 5: open holds by kind, the ban's end, "review due"; Release (released, or cancelled with
// the approved 0045 fraud deduction).
export function HoldTable({ holds }: { holds: Hold[] }) {
  const { t } = useI18n();
  const may = useViewer().can("bp.payout");
  const [releasing, setReleasing] = useState<Hold | null>(null);
  const columns = [
    col.accessor("user_id", { header: t("pay.creator"), cell: (c) => <code>{c.getValue()}</code> }),
    col.accessor("kind", { header: t("pay.hold.kind"), cell: (c) => t(`pay.hold.kind.${c.getValue()}`) }),
    col.accessor("placed_at", {
      header: t("pay.hold.placed"),
      cell: (c) => `${formatVientiane(c.getValue())} · ${c.row.original.placed_by}`,
    }),
    col.accessor("ends_at", {
      header: t("pay.hold.ends"),
      cell: (c) => (c.getValue() ? formatVientiane(c.getValue() ?? "") : "—"),
    }),
    col.accessor("review_due_at", {
      header: t("pay.hold.review"),
      cell: (c) =>
        c.row.original.review_due ? (
          <Pill tone="warn">{t("pay.hold.reviewDue")}</Pill>
        ) : (
          (c.getValue() && laoDay(c.getValue() ?? "")) || "—"
        ),
    }),
    col.accessor("reason", { header: t("pay.hold.reason"), cell: (c) => c.getValue() ?? c.row.original.event_id ?? "" }),
    col.display({
      id: "release",
      header: "",
      cell: (c) =>
        may && (
          <Button size="sm" onClick={() => setReleasing(c.row.original)}>
            {t("pay.hold.release")}
          </Button>
        ),
    }),
  ];
  return (
    <>
      <DataTable columns={columns} data={holds} rowId={(h) => h.id} label={t("pay.holds.title")} />
      {releasing && <ReleaseDialog hold={releasing} onClose={() => setReleasing(null)} />}
    </>
  );
}

// Rendered by the table, not by the hold's row: a refusal re-reads the holds before it reaches the
// dialog (onSettled is awaited), and the list drops a hold someone else released meanwhile. The
// dialog keeps the hold it was opened on until staff close it.
function ReleaseDialog({ hold, onClose }: { hold: Hold; onClose: () => void }) {
  const { t } = useI18n();
  const release = useReleaseHold();
  const [outcome, setOutcome] = useState<HoldOutcome>("released");
  const [request, setRequest] = useState("");
  return (
    <ReasonDialog
      open
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title={t("pay.hold.releaseTitle")}
      summary={
        <span>
          <code>{hold.user_id}</code> · {t(`pay.hold.kind.${hold.kind}`)}
        </span>
      }
      confirmLabel={t("pay.hold.release")}
      extra={
        <div className="grid gap-3">
          <Segmented
            label={t("pay.hold.outcome")}
            value={outcome}
            options={(["released", "cancelled"] as const).map((o) => ({ value: o, label: t(`pay.hold.outcome.${o}`) }))}
            onChange={setOutcome}
          />
          {outcome === "cancelled" && (
            <Label>
              {t("pay.hold.requestId")}
              <Input className="mono" value={request} onChange={(e) => setRequest(e.target.value)} />
            </Label>
          )}
        </div>
      }
      checkExtra={() => (releaseBody(outcome, "", request) ? null : t("pay.hold.requestIdBad"))}
      onConfirm={async (reason) => {
        const body = releaseBody(outcome, reason, request);
        if (!body) return;
        await release.mutateAsync({ id: hold.id, body });
        toast.success(t("pay.hold.releasedDone"));
      }}
    />
  );
}

export function PlaceHold() {
  const { t } = useI18n();
  const place = usePlaceHold();
  const [open, setOpen] = useState(false);
  const [user, setUser] = useState("");
  return (
    <>
      <Button
        onClick={() => {
          setUser("");
          setOpen(true);
        }}
      >
        {t("pay.hold.place")}
      </Button>
      <ReasonDialog
        open={open}
        onOpenChange={setOpen}
        title={t("pay.hold.place")}
        summary={t("pay.hold.placeHelp")}
        confirmLabel={t("pay.hold.place")}
        danger
        extra={
          <Label>
            {t("pay.hold.userId")}
            <Input className="mono" value={user} onChange={(e) => setUser(e.target.value)} />
          </Label>
        }
        checkExtra={() => (user.trim() ? null : t("pay.hold.userIdRequired"))}
        onConfirm={async (reason) => {
          await place.mutateAsync({ user_id: user.trim(), reason });
          toast.success(t("pay.hold.placedDone"));
        }}
      />
    </>
  );
}

// Creators the identity check keeps out of every batch, largest first, and the total (req. 4.1).
export function WaitingCard({ waiting }: { waiting: HeldList["waiting"] }) {
  const { t } = useI18n();
  const columns = [
    wcol.accessor("user_id", { header: t("pay.creator"), cell: (c) => <code>{c.getValue()}</code> }),
    wcol.accessor("owed_lak", {
      header: t("pay.owed"),
      meta: { align: "right" },
      cell: (c) => <span className="num font-semibold">{formatLAK(c.getValue())}</span>,
    }),
    wcol.accessor("owed_since", {
      header: t("pay.wait.since"),
      cell: (c) => <span className="mono">{c.getValue() ?? "—"}</span>,
    }),
  ];
  return (
    <Card className="grid gap-3">
      <CardTitle>{t("pay.wait.title")}</CardTitle>
      {waiting.period_month ? (
        <>
          <p className="m-0 text-sm text-muted">{t("pay.wait.help", { month: waiting.period_month })}</p>
          <p className="m-0 text-sm font-semibold">
            {t("pay.wait.total", { n: waiting.creators.length, total: formatLAK(waiting.total_lak) })}
          </p>
          <DataTable columns={columns} data={waiting.creators} rowId={(w) => w.user_id} label={t("pay.wait.title")} />
        </>
      ) : (
        <p className="m-0 text-sm text-muted">{t("pay.wait.noMonth")}</p>
      )}
    </Card>
  );
}
