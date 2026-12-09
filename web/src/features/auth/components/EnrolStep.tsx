import { type FormEvent, useState } from "react";
import { CopyButton } from "../../../components/CopyButton";
import { Button } from "../../../components/ui/button";
import type { BackendTokens } from "../../../lib/api/backend-client";
import { type Enrolment, identity } from "../../../lib/api/identity-client";
import { useAuthI18n } from "../i18n";
import { CodeField } from "./CodeField";
import { FormAlert } from "./FormAlert";

// Identity's staff TOTP enrolment (ID26, identity draft 3 §6.1): the enrolment code two super-admins
// issued and approved, sent with the backend token, returns the authenticator and 10 recovery
// codes once. No QR code (no library on this screen): the otpauth link opens an authenticator app
// on the same device, and the key can be typed into one. The first code then opens the session.
export function EnrolStep({
  backend,
  onDone,
  onBack,
  onError,
  error,
}: {
  backend: BackendTokens;
  onDone: () => void;
  onBack: () => void;
  onError: (e: unknown) => void;
  error: string | null;
}) {
  const { t } = useAuthI18n();
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [enrolment, setEnrolment] = useState<Enrolment | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      setEnrolment(await identity.enroll(backend.access_token, value.trim()));
    } catch (err) {
      onError(err);
    } finally {
      setBusy(false);
    }
  };

  if (enrolment) {
    const key = new URL(enrolment.otpauth_uri).searchParams.get("secret") ?? "";
    return (
      <div className="grid gap-4">
        <p className="m-0 text-sm text-muted">{t("auth.enrolAdd")}</p>
        <a href={enrolment.otpauth_uri} className="font-semibold text-ink underline">
          {t("auth.enrolOpen")}
        </a>
        <div className="flex items-center gap-2">
          <span className="text-sm font-semibold">{t("auth.enrolKey")}</span>
          <code className="min-w-0 flex-1 break-all font-mono text-sm">{key}</code>
          <CopyButton value={key} label={t("auth.enrolKey")} />
        </div>
        <p className="m-0 text-sm text-muted">{t("auth.enrolRecovery")}</p>
        <ol aria-label={t("auth.recoveryCode")} className="m-0 grid grid-cols-2 gap-1 pl-6 font-mono text-sm">
          {enrolment.recovery_codes.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ol>
        <Button variant="primary" size="lg" className="w-full" onClick={onDone}>
          {t("auth.enrolDone")}
        </Button>
      </div>
    );
  }
  return (
    <form onSubmit={submit} className="grid gap-5">
      <p className="m-0 text-sm text-muted">{t("auth.enrolHint")}</p>
      <CodeField label={t("auth.enrolCode")} recovery value={value} onChange={setValue} />
      <FormAlert text={error} />
      <Button type="submit" variant="primary" size="lg" className="w-full" disabled={busy}>
        {t("auth.enrolSubmit")}
      </Button>
      <button type="button" className="justify-self-start text-sm text-muted hover:text-ink" onClick={onBack}>
        {t("auth.back")}
      </button>
    </form>
  );
}
