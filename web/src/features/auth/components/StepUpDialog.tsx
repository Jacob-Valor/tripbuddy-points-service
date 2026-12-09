import { type FormEvent, useEffect, useState } from "react";
import { Button } from "../../../components/ui/button";
import { Dialog } from "../../../components/ui/dialog";
import { useAuthI18n } from "../i18n";
import { setReauthPrompt } from "../reauth";
import { useAuth } from "../SessionProvider";
import { signInError } from "../signin-errors";
import { CodeField } from "./CodeField";

// The prompt behind reauthenticate(): a staff API call refused with STEP_UP_REQUIRED or
// MFA_REQUIRED opens it over the page; the code goes to identity's staff step-up, which answers
// with a pass carrying a fresh auth_time, then the refused call is sent again (points-client).
// Cancel leaves the refusal on screen.
export function StepUpDialog() {
  const { t } = useAuthI18n();
  const { stepUp } = useAuth();
  const [answer, setAnswer] = useState<((proven: boolean) => void) | null>(null);
  const [value, setValue] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    setReauthPrompt(() => {
      const { promise, resolve } = Promise.withResolvers<boolean>();
      setAnswer(() => resolve);
      return promise;
    });
    return () => setReauthPrompt(null);
  }, []);

  const close = (proven: boolean) => {
    answer?.(proven);
    setAnswer(null);
    setValue("");
    setError(null);
  };
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      await stepUp(value);
      close(true);
    } catch (err) {
      setError(signInError(err, t).text);
      setValue("");
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open={answer !== null}
      onOpenChange={(open) => !open && close(false)}
      title={t("auth.stepUpTitle")}
      description={t("auth.stepUpPrompt")}
    >
      <form onSubmit={submit} className="grid gap-4">
        <CodeField label={t("auth.code")} recovery={false} value={value} onChange={setValue} />
        {error && (
          <p role="alert" className="text-sm text-red">
            {error}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => close(false)}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {t("common.confirm")}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
