import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { Search } from "lucide-react";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Button } from "../../../components/ui/button";
import { Card } from "../../../components/ui/card";
import { Input, Label } from "../../../components/ui/input";
import { Skeleton } from "../../../components/ui/skeleton";
import { fetchVoucherByCode, usePendingVoucherRefunds, useUserVouchers, useVoucherRefunds } from "../../../features/vouchers/api";
import { RefundTable } from "../../../features/vouchers/components/RefundTable";
import { VoucherTable } from "../../../features/vouchers/components/VoucherTable";
import { refundErrorText } from "../../../features/vouchers/errors";
import { useVoucherI18n as useI18n } from "../../../features/vouchers/i18n";
import { parseLookup } from "../../../features/vouchers/lookup";
import { REFUND_LIST_LIMIT } from "../../../features/vouchers/status";
import { adjustmentStatusValues } from "../../../lib/api/generated/admin";

export const Route = createLazyFileRoute("/_staff/vouchers/")({ component: Vouchers });

// One page for support: find a voucher (code or id), list a user's vouchers, and the refusal
// refund queue (Pending first: it is a queue for the second person).
function Vouchers() {
  const { t } = useI18n();
  const search = Route.useSearch();
  const status = search.status ?? "pending";
  const navigate = useNavigate({ from: "/vouchers/" });
  const [lookup, setLookup] = useState("");
  const [user, setUser] = useState(search.user ?? "");
  const [lookupError, setLookupError] = useState<string | null>(null);
  const [finding, setFinding] = useState(false);
  const list = useVoucherRefunds(status === "all" ? undefined : status);
  const pending = usePendingVoucherRefunds();
  const vouchers = useUserVouchers(search.user, search.before);

  const find = async () => {
    const l = parseLookup(lookup);
    setLookupError(l ? null : t("vch.invalid"));
    if (!l) return;
    if (l.kind === "id") {
      navigate({ to: "/vouchers/$voucherId", params: { voucherId: l.id } });
      return;
    }
    setFinding(true);
    try {
      const v = await fetchVoucherByCode(l.code);
      navigate({ to: "/vouchers/$voucherId", params: { voucherId: String(v.id) } });
    } catch (e) {
      setLookupError(refundErrorText(e, t));
    } finally {
      setFinding(false);
    }
  };

  return (
    <>
      <PageHeader title={t("nav.vouchers")} subtitle={t("vch.help")} />
      <Card className="grid max-w-3xl gap-4">
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void find();
          }}
        >
          <Label className="min-w-0 flex-1 basis-60">
            {t("vch.lookup")}
            <Input
              className="mono"
              placeholder="ABCD-EFGH-JK · #123"
              autoComplete="off"
              spellCheck={false}
              aria-invalid={!!lookupError}
              aria-describedby="voucher-lookup-help"
              value={lookup}
              onChange={(e) => setLookup(e.target.value)}
            />
          </Label>
          <Button type="submit" variant="primary" size="lg" disabled={finding}>
            <Search aria-hidden />
            {t("vch.find")}
          </Button>
        </form>
        <p
          id="voucher-lookup-help"
          className={lookupError ? "m-0 text-sm text-red" : "m-0 text-sm text-muted"}
          role={lookupError ? "alert" : undefined}
        >
          {lookupError ?? t("vch.lookupHelp")}
        </p>
        <form
          className="flex flex-wrap items-end gap-2 border-t border-line pt-4"
          onSubmit={(e) => {
            e.preventDefault();
            navigate({ search: { status: search.status, user: user.trim() || undefined } });
          }}
        >
          <Label className="min-w-0 flex-1 basis-60">
            {t("vch.user")}
            <Input
              className="mono"
              placeholder="u_…"
              autoComplete="off"
              spellCheck={false}
              value={user}
              onChange={(e) => setUser(e.target.value)}
            />
          </Label>
          <Button type="submit" variant="secondary" size="lg">
            {t("vch.showUser")}
          </Button>
        </form>
      </Card>
      {search.user && (
        <section className="grid gap-2">
          <h2 className="m-0 text-lg font-semibold">{t("vch.userVouchers", { user: search.user })}</h2>
          <QueryState query={vouchers} skeleton={<Skeleton className="h-48 w-full rounded-card" />}>
            {(page) => (
              <div className="grid gap-2">
                {page.vouchers.length === 0 ? (
                  <p className="m-0 text-sm text-muted">{t("vch.empty")}</p>
                ) : (
                  <VoucherTable rows={page.vouchers} />
                )}
                <div className="flex gap-2">
                  {search.before && (
                    <Button variant="secondary" onClick={() => navigate({ search: { ...search, before: undefined } })}>
                      {t("vch.newest")}
                    </Button>
                  )}
                  {page.next_before && (
                    <Button variant="secondary" onClick={() => navigate({ search: { ...search, before: page.next_before } })}>
                      {t("vch.older")}
                    </Button>
                  )}
                </div>
              </div>
            )}
          </QueryState>
        </section>
      )}
      <section className="grid gap-3">
        <div className="grid gap-1">
          <h2 className="m-0 text-lg font-semibold">{t("vch.queue")}</h2>
          <p className="m-0 text-sm text-muted">{t("vch.queueHelp")}</p>
        </div>
        <nav aria-label={t("ks.state")} className="flex flex-wrap gap-1 self-start rounded-control bg-hover p-0.5">
          {[...adjustmentStatusValues, "all" as const].map((s) => (
            <button
              key={s}
              type="button"
              aria-pressed={status === s}
              onClick={() => navigate({ search: { ...search, status: s } })}
              className="inline-flex h-8 items-center gap-2 rounded-nested px-3 text-sm text-ink-2 hover:text-ink aria-pressed:bg-surface aria-pressed:font-semibold aria-pressed:text-ink aria-pressed:shadow-card"
            >
              {s === "all" ? t("adj.all") : t(`adj.status.${s}`)}
              {s === "pending" && (pending.data?.length ?? 0) > 0 && (
                <span className="num rounded-pill bg-orange-bg px-1.5 text-xs text-orange">{pending.data?.length}</span>
              )}
            </button>
          ))}
        </nav>
        <QueryState query={list} skeleton={<Skeleton className="h-64 w-full rounded-card" />}>
          {(rows) => (
            <div className="grid gap-2">
              {rows.length === 0 ? <p className="m-0 text-sm text-muted">{t("vch.refund.none")}</p> : <RefundTable rows={rows} />}
              {rows.length >= REFUND_LIST_LIMIT && (
                <p className="m-0 text-sm text-muted">{t("vch.refund.capped", { n: REFUND_LIST_LIMIT })}</p>
              )}
            </div>
          )}
        </QueryState>
      </section>
    </>
  );
}
