import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { Skeleton } from "../../../components/ui/skeleton";
import { useRewards } from "../../../features/vouchers/api";
import { RewardTable } from "../../../features/vouchers/components/RewardTable";
import { useVoucherI18n as useI18n } from "../../../features/vouchers/i18n";
import { VENDOR_ID } from "../../../features/vouchers/rewards";

export const Route = createLazyFileRoute("/_staff/rewards/")({ component: Rewards });

function Rewards() {
  const { t } = useI18n();
  const search = Route.useSearch();
  const navigate = useNavigate({ from: "/rewards/" });
  const [vendor, setVendor] = useState(search.vendor ?? "");
  const [invalid, setInvalid] = useState(false);
  const list = useRewards(search.vendor, search.after);
  return (
    <>
      <PageHeader title={t("nav.rewards")} subtitle={t("vch.rewards.help")} />
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          const v = vendor.trim();
          const ok = v === "" || VENDOR_ID.test(v);
          setInvalid(!ok);
          if (ok) navigate({ search: { vendor: v || undefined } });
        }}
      >
        <Label>
          {t("vch.rewards.vendor")}
          <Input
            className="mono"
            autoComplete="off"
            spellCheck={false}
            aria-invalid={invalid}
            value={vendor}
            onChange={(e) => setVendor(e.target.value)}
          />
        </Label>
        <Button type="submit" variant="primary" size="lg">
          {t("vch.rewards.filter")}
        </Button>
        {search.vendor && (
          <Button
            variant="secondary"
            size="lg"
            onClick={() => {
              setVendor("");
              navigate({ search: {} });
            }}
          >
            {t("vch.rewards.clear")}
          </Button>
        )}
      </form>
      {invalid && (
        <p role="alert" className="m-0 text-sm text-red">
          {t("vch.rewards.invalid")}
        </p>
      )}
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(page) => (
          <div className="grid gap-2">
            {page.rewards.length === 0 ? (
              <p className="m-0 text-sm text-muted">{t("vch.rewards.empty")}</p>
            ) : (
              <RewardTable rows={page.rewards} />
            )}
            <div className="flex gap-2">
              {search.after && (
                <Button variant="secondary" onClick={() => navigate({ search: { vendor: search.vendor } })}>
                  {t("vch.rewards.first")}
                </Button>
              )}
              {page.next_after && (
                <Button
                  variant="secondary"
                  onClick={() => navigate({ search: { vendor: search.vendor, after: page.next_after } })}
                >
                  {t("vch.rewards.more")}
                </Button>
              )}
            </div>
          </div>
        )}
      </QueryState>
    </>
  );
}
