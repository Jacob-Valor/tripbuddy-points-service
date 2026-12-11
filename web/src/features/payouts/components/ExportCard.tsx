import { createColumnHelper } from "@tanstack/react-table";
import { Download } from "lucide-react";
import { toast } from "sonner";
import { DataTable, type features } from "../../../components/DataTable";
import { Button } from "../../../components/ui/button";
import { Card, CardTitle } from "../../../components/ui/card";
import { Pill } from "../../../components/ui/pill";
import { errorText } from "../../../lib/api/errors";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { useDownload } from "../api";
import { usePayoutsI18n as useI18n } from "../i18n";
import { type Batch, batchActions, type Export, exportNotes } from "../payouts";
import { useViewer } from "./viewer";

const col = createColumnHelper<typeof features, Export>();

// Screen 3: the file (fresh sign-in), every past download with its check, the lines a hold or a
// bank change removed and the lines already paid.
export function ExportCard({ batch }: { batch: Batch }) {
  const { t } = useI18n();
  const download = useDownload();
  const mayExport = batchActions(batch, useViewer()).includes("export");
  const notes = exportNotes(batch.lines ?? []);
  const columns = [
    col.accessor("exported_at", { header: t("pay.exportedAt"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("exported_by", { header: t("pay.exportedBy") }),
    col.accessor("row_count", {
      header: t("pay.rows"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue()}</span>,
    }),
    col.accessor("file_net_lak", {
      header: t("pay.net"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{formatLAK(c.getValue())}</span>,
    }),
    col.accessor("matched", {
      header: "",
      cell: (c) => <Pill tone={c.getValue() ? "ok" : "bad"}>{c.getValue() ? t("pay.matched") : t("pay.notMatched")}</Pill>,
    }),
  ];
  if (batch.status !== "approved" && batch.status !== "closed") return null;
  return (
    <Card className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <CardTitle>{t("pay.export.title")}</CardTitle>
        {mayExport && (
          <Button
            variant="primary"
            disabled={download.isPending}
            onClick={() =>
              download.mutateAsync(batch).then(
                () => toast.success(t("pay.downloaded")),
                (e) => toast.error(errorText(e, t)),
              )
            }
          >
            <Download aria-hidden />
            {t("pay.download")}
          </Button>
        )}
      </div>
      <p className="m-0 text-sm text-muted">{t("pay.export.help")}</p>
      {notes.removed > 0 && <p className="m-0 text-sm text-orange">{t("pay.removed", { n: notes.removed })}</p>}
      {notes.paid > 0 && <p className="m-0 text-sm">{t("pay.alreadyPaid", { n: notes.paid })}</p>}
      <DataTable columns={columns} data={batch.exports ?? []} rowId={(e) => e.id} label={t("pay.export.title")} />
    </Card>
  );
}
