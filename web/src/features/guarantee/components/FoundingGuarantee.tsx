import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import type { features } from "../../../components/DataTable";
import { formatLAK } from "../../../lib/money";
import type { Creator } from "../../creators/api";
import { type GuaranteeCreator, monthSpan, type Summary } from "../guarantee";
import { useGuaranteeI18n as useI18n } from "../i18n";
import { OutcomePill } from "./MonthView";

const col = createColumnHelper<typeof features, Creator>();

// Req. 3 on the Founding Creators page: the lifetime totals against the 10 creators ever.
export function GuaranteeLifetime({ s }: { s: Summary }) {
  const { t } = useI18n();
  return (
    <p className="m-0 num text-sm">
      {t("gua.lifetime", { n: s.approved_creators, max: s.max_creators, lak: formatLAK(s.approved_lak) })}
    </p>
  );
}

// Req. 3's columns next to 0041's list: each creator's guarantee months, every month's outcome
// (linking to its review), and the approved top-ups. A creator the summary does not list has no
// guarantee month yet.
export function useGuaranteeColumns(s: Summary | undefined) {
  const { t } = useI18n();
  const byUser = new Map<string, GuaranteeCreator>((s?.creators ?? []).map((c) => [c.user_id, c]));
  const of = (c: { row: { original: Creator } }) => byUser.get(c.row.original.user_id);
  return [
    col.display({ id: "guaranteeMonths", header: t("gua.months"), cell: (c) => monthSpan(of(c)?.guarantee_months ?? []) ?? "—" }),
    col.display({
      id: "guaranteeOutcomes",
      header: t("gua.monthOutcomes"),
      cell: (c) => {
        const months = of(c)?.months ?? [];
        if (months.length === 0) return "—";
        return (
          <ul className="m-0 flex list-none flex-wrap gap-2 p-0">
            {months.map((m) => (
              <li key={m.month} className="inline-flex items-center gap-1">
                <Link to="/guarantee" search={{ month: m.month }} className="mono text-sm hover:underline">
                  {m.month}
                </Link>
                <OutcomePill outcome={m.outcome} />
              </li>
            ))}
          </ul>
        );
      },
    }),
    col.display({
      id: "guaranteeApproved",
      header: t("gua.approvedCount"),
      cell: (c) => <span className="num">{of(c)?.approved_count ?? 0}</span>,
    }),
  ];
}
