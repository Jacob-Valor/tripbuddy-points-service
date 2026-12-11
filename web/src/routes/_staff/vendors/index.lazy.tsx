import { createLazyFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { CardTitle } from "../../../components/ui/card";
import { useSettings } from "../../../features/auth/me";
import { useFundsI18n as useI18n } from "../../../features/funds/i18n";
import { useVendorPayments, useVendors } from "../../../features/vendors/api";
import { PaymentDecisionDialog, type PaymentPick } from "../../../features/vendors/components/PaymentDecisionButtons";
import { PaymentTable } from "../../../features/vendors/components/PaymentTable";
import { VendorTable } from "../../../features/vendors/components/VendorTable";

export const Route = createLazyFileRoute("/_staff/vendors/")({ component: Vendors });

// Every vendor's LAK payable (intent 0026) and the payments waiting for a second person.
function Vendors() {
  const { t } = useI18n();
  const settings = useSettings();
  const vendors = useVendors();
  const pending = useVendorPayments("pending");
  const [pick, setPick] = useState<PaymentPick | null>(null);
  return (
    <>
      <PageHeader
        title={t("nav.vendors")}
        subtitle={t("vendors.help", {
          ready: settings?.vendor_statement_ready_day ?? 3,
          disputes: settings?.vendor_disputes_by_day ?? 7,
          pay: settings?.vendor_pay_by_day ?? 10,
        })}
      />
      {(pending.data?.length ?? 0) > 0 && (
        <section className="grid gap-3">
          <CardTitle>{t("vendors.pendingTitle")}</CardTitle>
          <PaymentTable rows={pending.data} loading={pending.isLoading} label={t("vendors.pendingTitle")} onPick={setPick} />
        </section>
      )}
      {pick && <PaymentDecisionDialog pick={pick} onClose={() => setPick(null)} />}
      {vendors.data?.length === 0 ? (
        <p className="m-0 text-sm text-muted">{t("vendors.empty")}</p>
      ) : (
        <VendorTable rows={vendors.data} loading={vendors.isLoading} />
      )}
    </>
  );
}
