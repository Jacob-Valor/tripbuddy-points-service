import { createLazyFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { ChevronLeft, Download } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { Skeleton } from "../../../components/ui/skeleton";
import { useSettings } from "../../../features/auth/me";
import { useCan } from "../../../features/auth/SessionProvider";
import { useFundsI18n as useI18n } from "../../../features/funds/i18n";
import { MONTH, previousLaoMonth } from "../../../features/statements/addsUp";
import { downloadVendorStatement, useVendorStatement } from "../../../features/vendors/api";
import { OpenDisputeButton } from "../../../features/vendors/components/DisputeButtons";
import { PaymentDialog } from "../../../features/vendors/components/PaymentDialog";
import { VendorStatementCard } from "../../../features/vendors/components/VendorStatementCard";
import { errorText } from "../../../lib/api/errors";

export const Route = createLazyFileRoute("/_staff/vendors/$vendorId")({ component: VendorStatementPage });

// One vendor's statement for a finished Lao month (Spec §5.2); MONTH_NOT_FINISHED and the other
// refusals show as QueryState shows any: "CODE: message".
function VendorStatementPage() {
  const { t } = useI18n();
  const { vendorId } = Route.useParams();
  const search = Route.useSearch();
  const navigate = useNavigate({ from: "/vendors/$vendorId" });
  const month = search.month ?? previousLaoMonth(new Date());
  const [picked, setPicked] = useState(month);
  const statement = useVendorStatement(vendorId, month);
  const settings = useSettings();
  const mayPay = useCan("bp.adjust");
  const mayDownload = useCan("bp.report");
  return (
    <>
      <Link to="/vendors" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("vendors.back")}
      </Link>
      <PageHeader title={<code>{vendorId}</code>} subtitle={`${t("vendors.month")} ${month}`} />
      <Link to="/vendors/$vendorId/staff" params={{ vendorId }} className="text-sm text-ink-2 hover:text-ink hover:underline">
        {t("vendors.staffLink")}
      </Link>
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (MONTH.test(picked)) navigate({ search: { month: picked } });
        }}
      >
        <Label>
          {t("vendors.month")}
          <Input type="month" value={picked} onChange={(e) => setPicked(e.target.value)} />
        </Label>
        <Button type="submit" variant="secondary" size="lg">
          {t("vendors.show")}
        </Button>
        {mayDownload && (
          <Button
            type="button"
            variant="secondary"
            size="lg"
            onClick={() => downloadVendorStatement(vendorId, month).catch((e) => toast.error(errorText(e, t)))}
          >
            <Download aria-hidden />
            {t("vendors.download")}
          </Button>
        )}
      </form>
      <QueryState query={statement} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(s) => (
          <>
            <div className="flex flex-wrap gap-2">
              {mayPay && settings && <PaymentDialog s={s} settings={settings} />}
              <OpenDisputeButton s={s} />
            </div>
            <VendorStatementCard s={s} />
          </>
        )}
      </QueryState>
    </>
  );
}
