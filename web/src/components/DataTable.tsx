import { type Cell, type ColumnDef, type RowData, tableFeatures, useTable } from "@tanstack/react-table";
import type { ReactNode } from "react";
import { cn } from "../lib/cn";
import { useI18n } from "../lib/i18n";
import { Skeleton } from "./ui/skeleton";

export const features = tableFeatures({ columnMeta: {} as { align?: "left" | "right" } });

// Rows come from the server one page at a time (no client paging, sorting or filtering). Rows are
// keyed by rowId, never by position: any refetch or a change of month or batch can add, drop or
// reorder rows, and a cell's state (an open dialog) must stay with its item. rowId names the item
// itself, with its parent (month, batch, vendor) when the row carries one.
export function DataTable<T extends RowData>({
  columns,
  data,
  rowId,
  loading,
  label,
}: {
  // biome-ignore lint/suspicious/noExplicitAny: each column has its own value type
  columns: ColumnDef<typeof features, T, any>[];
  data: T[] | undefined;
  rowId: (row: T) => string;
  loading?: boolean;
  label: string;
}) {
  const { t } = useI18n();
  const table = useTable({ features, columns, data: data ?? [], getRowId: (row) => rowId(row) });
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
                    {renderCell(cell)}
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

// A cell's template is called, not mounted as a component as FlexRender does: the columns are
// rebuilt whenever the values they close over change, and a new component type would remount the
// cell and drop its state, such as an open decision dialog showing a refusal.
function renderCell<T extends RowData>(cell: Cell<typeof features, T>): ReactNode {
  const template = cell.column.columnDef.cell;
  return typeof template === "function" ? template(cell.getContext()) : template;
}
