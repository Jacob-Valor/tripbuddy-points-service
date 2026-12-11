import { Ban, LogIn, ShieldCheck } from "lucide-react";
import { type FormEvent, type ReactNode, useState } from "react";
import { toast } from "sonner";
import { QueryState } from "../../../components/QueryState";
import { Button } from "../../../components/ui/button";
import { Card, CardTitle } from "../../../components/ui/card";
import { Dialog } from "../../../components/ui/dialog";
import { Input, Label, Textarea } from "../../../components/ui/input";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import type { BanBody, BanChange, BanRecord } from "../../../lib/api/backend-ban";
import { formatVientiane } from "../../../lib/dates";
import { useAuth, useCan } from "../../auth/SessionProvider";
import { type Attempt, attemptFor, BAN_MAX_DAYS, BAN_MIN_REASON, type BanInput, banError, checkBan, checkUnban } from "../ban";
import { useBackendBan, useBan, useUnban } from "../banApi";
import { type UserStatusKey, type UserStatusTranslate, useUserStatusI18n } from "../i18n";

// Ban, timed ban and unban (intent 0059) call tripbuddy-backend, the owner of bans, with the staff
// member's backend token. Shown only with bp.ban; the backend allows only its super-admin role and
// checks step-up.
export function BanPanel({ userId }: { userId: string }) {
  const { t } = useUserStatusI18n();
  const mayBan = useCan("bp.ban");
  const q = useBackendBan(userId);
  const [dialog, setDialog] = useState<"ban" | "unban" | null>(null);
  if (!mayBan) return null;
  return (
    <section aria-labelledby="backend-ban-title">
      <Card className="grid content-start gap-3">
        <CardTitle id="backend-ban-title" className="text-base">
          {t("ban.title")}
        </CardTitle>
        <QueryState query={q} skeleton={<Skeleton className="h-24 w-full" />}>
          {(b) => (
            <>
              <BanState b={b} t={t} />
              <div className="flex flex-wrap gap-2">
                {b.banned ? (
                  <Button variant="secondary" onClick={() => setDialog("unban")}>
                    <ShieldCheck aria-hidden />
                    {t("ban.unban")}
                  </Button>
                ) : (
                  <Button variant="danger" onClick={() => setDialog("ban")}>
                    <Ban aria-hidden />
                    {t("ban.ban")}
                  </Button>
                )}
              </div>
              <BanHistory items={b.history} t={t} />
            </>
          )}
        </QueryState>
        <p className="m-0 border-t border-line pt-3 text-xs text-muted">{t("ban.pointsNote")}</p>
        {dialog === "ban" && <BanDialog userId={userId} onClose={() => setDialog(null)} />}
        {dialog === "unban" && <UnbanDialog userId={userId} onClose={() => setDialog(null)} />}
      </Card>
    </section>
  );
}

function kindText(kind: BanRecord["kind"], t: UserStatusTranslate): string {
  return kind ? t(`ban.kind.${kind}` as UserStatusKey) : t("ban.kind.none");
}

function BanState({ b, t }: { b: BanRecord; t: UserStatusTranslate }) {
  const rows: [string, ReactNode][] = [
    [
      t("ban.state"),
      <Pill key="s" tone={b.banned ? "bad" : "ok"}>
        {b.banned ? t("userStatus.banned") : t("userStatus.notBanned")}
      </Pill>,
    ],
  ];
  if (b.banned) rows.push([t("ban.kind"), kindText(b.kind, t)]);
  if (b.banned && b.until) rows.push([t("ban.until"), formatVientiane(b.until)]);
  if (b.changed_at) rows.push([t("ban.changedAt"), `${formatVientiane(b.changed_at)} · ${b.changed_by ?? "—"}`]);
  rows.push([
    t("userStatus.version"),
    <span key="v" className="mono">
      {b.version}
    </span>,
  ]);
  return (
    <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
      {rows.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-muted">{k}</dt>
          <dd className="m-0">{v}</dd>
        </div>
      ))}
    </dl>
  );
}

export function BanHistory({ items, t }: { items: BanChange[]; t: UserStatusTranslate }) {
  if (items.length === 0) return <p className="m-0 text-sm text-muted">{t("ban.noHistory")}</p>;
  return (
    <section aria-label={t("ban.history")} className="grid gap-2">
      <h3 className="m-0 text-sm font-semibold">{t("ban.history")}</h3>
      <ul className="m-0 grid list-none gap-2 p-0">
        {items.map((c) => (
          <li key={c.id} className="rounded-control border border-line p-2 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              <Pill tone={c.banned ? "bad" : "ok"}>
                {!c.banned ? t("ban.unbanned") : c.kind ? kindText(c.kind, t) : t("userStatus.banned")}
              </Pill>
              {c.until && <span>{t("ban.untilShort", { time: formatVientiane(c.until) })}</span>}
              <span className="text-muted">
                {formatVientiane(c.changed_at)} · {c.changed_by ?? t("ban.history.noActor")}
              </span>
            </div>
            <p className={c.reason === null ? "m-0 mt-1 text-muted" : "m-0 mt-1"}>{c.reason ?? t("ban.history.noReason")}</p>
            <p className="m-0 mt-1 text-xs text-muted">
              {c.source === null ? t("ban.history.noSource") : t("ban.history.source", { source: c.source })}
              {c.version !== null && ` · ${t("ban.history.version", { n: c.version })}`}
            </p>
          </li>
        ))}
      </ul>
    </section>
  );
}

// A refused or failed call in this screen's words; signing in again clears STEP_UP_REQUIRED and an
// expired backend token, and brings the person back to this page.
function BanErrorText({ e, t }: { e: unknown; t: UserStatusTranslate }) {
  const { signOut } = useAuth();
  const { key, signIn, detail } = banError(e);
  return (
    <div role="alert" className="grid gap-2 text-sm text-red">
      {key && <p className="m-0">{t(key)}</p>}
      {detail && <p className="m-0 mono text-xs">{detail}</p>}
      {signIn && (
        <Button size="sm" variant="secondary" className="justify-self-start" onClick={signOut}>
          <LogIn aria-hidden />
          {t("ban.signInAgain")}
        </Button>
      )}
    </div>
  );
}

function BanDialog({ userId, onClose }: { userId: string; onClose: () => void }) {
  const { t } = useUserStatusI18n();
  const ban = useBan(userId);
  const [input, setInput] = useState<BanInput>({ kind: "timed", until: "", reason: "" });
  const [problem, setProblem] = useState<string | null>(null);
  const [confirming, setConfirming] = useState<BanBody | null>(null);
  const [attempt, setAttempt] = useState<Attempt | null>(null);
  const [error, setError] = useState<unknown>(null);

  const send = async (body: BanBody) => {
    const a = attemptFor(attempt, body);
    setAttempt(a);
    setError(null);
    try {
      await ban.mutateAsync({ body, key: a.key });
      toast.success(t("ban.done"));
      onClose();
    } catch (e) {
      setError(e);
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const r = checkBan(input, Date.now());
    if ("problem" in r) {
      setProblem(t(`ban.problem.${r.problem}` as UserStatusKey, { n: BAN_MIN_REASON, days: BAN_MAX_DAYS }));
      return;
    }
    setProblem(null);
    // A cheating ban is the heavier one, so it takes one more, explicit step. It does not cost the user
    // points or vouchers yet: no forfeit is built for it.
    if (r.body.kind === "cheating") setConfirming(r.body);
    else void send(r.body);
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t("ban.banTitle")}>
      {confirming ? (
        <div className="grid gap-4">
          <div className="rounded-control border border-red bg-red-bg p-3 text-sm">
            <p className="m-0 font-semibold">{t("ban.confirmCheating", { user: userId })}</p>
            <p className="m-0 mt-1">{t("ban.cheatingEffect")}</p>
          </div>
          {error !== null && <BanErrorText e={error} t={t} />}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setConfirming(null)}>
              {t("ban.back")}
            </Button>
            <Button variant="danger" disabled={ban.isPending} onClick={() => send(confirming)}>
              {t("ban.confirmCheatingButton")}
            </Button>
          </div>
        </div>
      ) : (
        <form onSubmit={submit} className="grid gap-4">
          <div className="rounded-control border border-line bg-raised p-3 text-sm">
            <code>{userId}</code>
          </div>
          <fieldset className="m-0 grid gap-2 border-0 p-0">
            <legend className="mb-1 text-sm font-semibold">{t("ban.kind")}</legend>
            {(["timed", "cheating"] as const).map((k) => (
              <label key={k} className="flex items-start gap-2 text-sm">
                <input
                  type="radio"
                  name="ban-kind"
                  value={k}
                  checked={input.kind === k}
                  onChange={() => setInput({ ...input, kind: k })}
                  className="mt-1"
                />
                <span>
                  <span className="font-semibold">{t(`ban.kind.${k}` as UserStatusKey)}</span>
                  <span className="block text-muted">{t(`ban.kindHelp.${k}` as UserStatusKey)}</span>
                </span>
              </label>
            ))}
          </fieldset>
          {input.kind === "timed" && (
            <Label>
              {t("ban.untilLabel", { days: BAN_MAX_DAYS })}
              <Input type="datetime-local" value={input.until} onChange={(e) => setInput({ ...input, until: e.target.value })} />
            </Label>
          )}
          <Label>
            {t("common.reason", { n: BAN_MIN_REASON })}
            <Textarea value={input.reason} onChange={(e) => setInput({ ...input, reason: e.target.value })} />
          </Label>
          <p className="m-0 text-xs text-muted">{t("ban.reasonPrivate")}</p>
          {problem && <p className="m-0 text-sm text-red">{problem}</p>}
          {error !== null && <BanErrorText e={error} t={t} />}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={onClose}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" variant="danger" disabled={ban.isPending}>
              {t("ban.ban")}
            </Button>
          </div>
        </form>
      )}
    </Dialog>
  );
}

function UnbanDialog({ userId, onClose }: { userId: string; onClose: () => void }) {
  const { t } = useUserStatusI18n();
  const unban = useUnban(userId);
  const [reason, setReason] = useState("");
  const [problem, setProblem] = useState(false);
  const [attempt, setAttempt] = useState<Attempt | null>(null);
  const [error, setError] = useState<unknown>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const r = checkUnban(reason);
    setProblem(r === null);
    if (r === null) return;
    const a = attemptFor(attempt, { reason: r });
    setAttempt(a);
    setError(null);
    try {
      await unban.mutateAsync({ reason: r, key: a.key });
      toast.success(t("ban.undone"));
      onClose();
    } catch (x) {
      setError(x);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t("ban.unbanTitle")}>
      <form onSubmit={submit} className="grid gap-4">
        <div className="rounded-control border border-line bg-raised p-3 text-sm">
          <code>{userId}</code>
        </div>
        <Label>
          {t("common.reason", { n: BAN_MIN_REASON })}
          <Textarea value={reason} onChange={(e) => setReason(e.target.value)} />
        </Label>
        <p className="m-0 text-xs text-muted">{t("ban.reasonPrivate")}</p>
        {problem && <p className="m-0 text-sm text-red">{t("ban.problem.reasonShort", { n: BAN_MIN_REASON })}</p>}
        {error !== null && <BanErrorText e={error} t={t} />}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" variant="primary" disabled={unban.isPending}>
            {t("ban.unban")}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
