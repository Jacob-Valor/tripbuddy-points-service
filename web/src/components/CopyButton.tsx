import { Copy } from "lucide-react";
import { toast } from "sonner";
import { useI18n } from "../lib/i18n";

// Ids are long and staff paste them into chats and tickets.
export function CopyButton({ value, label }: { value: string; label: string }) {
  const { t } = useI18n();
  return (
    <button
      type="button"
      aria-label={t("common.copy", { what: label })}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value);
          toast.success(t("common.copied", { what: label }));
        } catch {
          toast.error(t("common.copyFailed"));
        }
      }}
      className="inline-grid size-7 shrink-0 place-items-center rounded-nested text-muted hover:bg-hover hover:text-ink [&_svg]:size-3.5"
    >
      <Copy aria-hidden />
    </button>
  );
}
