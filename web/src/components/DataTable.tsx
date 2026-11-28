import { type ColumnDef, type RowData, tableFeatures, useTable } from "@tanstack/react-table";
import { cn } from "../lib/cn";
import { useI18n } from "../lib/i18n";
import { Skeleton } from "./ui/skeleton";

export const features = tableFeatures({ columnMeta: {} as { align?: "left" | "right" } });

// Rows come from the server one page at a time (no client paging, sorting or filtering).
export function DataTable<T extends RowData>({
  columns,
  data,
  loading,
  label,
}: {
  // biome-ignore lint/suspicious/noExplicitAny: each column has its own value type
  columns: ColumnDef<typeof features, T, any>[];
  data: T[] | undefined;
  loading?: boolean;
  label: string;
}) {
  const { t } = useI18n();
  const table = useTable({ features, columns, data: data ?? [] });
  if (loading) return <Skeleton className="h-32 w-full rounded-card" />;
  return (
    <div className="overflow-x-auto rounded-card border border-line bg-surface shadow-card">
      {/* A floor on the width: on phones the table scrolls inside its card instead of squeezing ids. */}
      <table className="w-full min-w-[44rem] border-collapse text-base" aria-label={label}>
        <thead className="bg-raised">
          {table.getHeaderGroups().map((hg) => (
            <tr key={hg.id}>
              {hg.headers.map((h) => (
                <th
                  key={h.id}
                  className={cn(
                    "h-10 px-4 text-left text-xs font-semibold whitespace-nowrap text-muted",
                    h.column.columnDef.meta?.align === "right" && "num text-right",
                  )}
                >
                  <table.FlexRender header={h} />
                </th>
              ))}
            </tr>
          ))}
        </thead>
        <tbody>
          {table.getRowModel().rows.length === 0 ? (
            <tr>
              <td colSpan={columns.length} className="px-4 py-8 text-center text-muted">
                {t("common.empty")}
              </td>
            </tr>
          ) : (
            table.getRowModel().rows.map((row) => (
              <tr key={row.id} className="border-t border-line hover:bg-raised">
                {row.getAllCells().map((cell) => (
                  <td
                    key={cell.id}
                    className={cn("h-12 px-4 py-2", cell.column.columnDef.meta?.align === "right" && "num text-right")}
                  >
                    <table.FlexRender cell={cell} />
                  </td>
                ))}
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}
