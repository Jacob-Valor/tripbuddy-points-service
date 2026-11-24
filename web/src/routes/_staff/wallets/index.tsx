import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { Button } from "../../../components/ui/button";
import { Input } from "../../../components/ui/input";
import { useI18n } from "../../../lib/i18n";

export const Route = createFileRoute("/_staff/wallets/")({ component: WalletSearch });

function WalletSearch() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const [userId, setUserId] = useState("");
  return (
    <>
      <PageHeader title={t("nav.wallets")} />
      <form
        className="flex max-w-xl gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (userId.trim()) navigate({ to: "/wallets/$userId", params: { userId: userId.trim() } });
        }}
      >
        <Input
          aria-label={t("wallet.userId")}
          placeholder={t("wallet.userId")}
          value={userId}
          onChange={(e) => setUserId(e.target.value)}
        />
        <Button type="submit" variant="primary">
          {t("wallet.open")}
        </Button>
      </form>
    </>
  );
}
