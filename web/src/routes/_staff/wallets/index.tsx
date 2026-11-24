import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { History, Wallet } from "lucide-react";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { Button } from "../../../components/ui/button";
import { Card } from "../../../components/ui/card";
import { Input, Label } from "../../../components/ui/input";
import { RECENT_KEY } from "../../../features/wallets/filter";
import { useI18n } from "../../../lib/i18n";

export const Route = createFileRoute("/_staff/wallets/")({ component: WalletSearch });

function readRecent(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(RECENT_KEY) ?? "[]");
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function WalletSearch() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const [userId, setUserId] = useState("");
  const recent = readRecent();
  return (
    <>
      <PageHeader title={t("nav.wallets")} subtitle={t("wallet.lookupHelp")} />
      <Card className="grid max-w-2xl gap-5">
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (userId.trim()) navigate({ to: "/wallets/$userId", params: { userId: userId.trim() } });
          }}
        >
          <Label className="min-w-0 flex-1 basis-60">
            {t("wallet.userId")}
            <Input
              className="mono"
              placeholder="u_…"
              autoComplete="off"
              spellCheck={false}
              value={userId}
              onChange={(e) => setUserId(e.target.value)}
            />
          </Label>
          <Button type="submit" variant="primary" size="lg" className="max-[600px]:w-full">
            <Wallet aria-hidden />
            {t("wallet.open")}
          </Button>
        </form>
        {recent.length > 0 && (
          <div className="grid gap-2 border-t border-line pt-4">
            <span className="flex items-center gap-1.5 text-xs font-semibold text-muted [&_svg]:size-3.5">
              <History aria-hidden />
              {t("wallet.recent")}
            </span>
            <ul className="m-0 flex list-none flex-wrap gap-2 p-0">
              {recent.map((id) => (
                <li key={id}>
                  <Link
                    to="/wallets/$userId"
                    params={{ userId: id }}
                    className="mono inline-flex h-8 items-center rounded-pill border border-line bg-raised px-3 hover:bg-hover"
                  >
                    {id}
                  </Link>
                </li>
              ))}
            </ul>
          </div>
        )}
      </Card>
    </>
  );
}
