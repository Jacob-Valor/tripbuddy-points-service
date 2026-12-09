import { zodResolver } from "@hookform/resolvers/zod";
import { Eye, EyeOff } from "lucide-react";
import { type FormEvent, useId, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { type BackendTokens, backendAuth } from "../../../lib/api/backend-client";
import { identity } from "../../../lib/api/identity-client";
import { useAuthI18n } from "../i18n";
import { useAuth } from "../SessionProvider";
import { signInError } from "../signin-errors";
import { sessionFrom } from "../staff-pass";
import { Buddies } from "./Buddies";
import { CodeField } from "./CodeField";
import { EnrolStep } from "./EnrolStep";
import { FormAlert } from "./FormAlert";

const schema = z.object({ email: z.email(), password: z.string().min(1) });

// ID26 sign-in: the password signs in to tripbuddy-backend as before; the authenticator code (or a
// recovery code) then opens identity's staff session with that backend token. Without an
// authenticator, the enrolment step sets one up with the code a team lead gave.
type Step = { kind: "password" } | { kind: "code"; backend: BackendTokens } | { kind: "enrol"; backend: BackendTokens };

export function SignInForm({ onDone }: { onDone: () => void }) {
  const { t } = useAuthI18n();
  const [step, setStep] = useState<Step>({ kind: "password" });
  const [error, setError] = useState<string | null>(null);
  const fail = (e: unknown) => {
    const r = signInError(e, t);
    setError(r.text);
    if (r.back === "password") setStep({ kind: "password" });
    if (r.back === "enrol" && step.kind !== "password") setStep({ kind: "enrol", backend: step.backend });
  };
  const go = (next: Step) => {
    setError(null);
    setStep(next);
  };
  return (
    <div className="grid w-[400px] max-w-[calc(100vw-2rem)] gap-5 rounded-card border border-line bg-surface p-8 shadow-pop max-[600px]:p-6">
      <Buddies />
      <div className="grid gap-1 text-center">
        <h1 className="m-0 text-2xl font-bold">{t("auth.heading")}</h1>
        <p className="m-0 text-base text-muted">{t("auth.title")}</p>
      </div>
      {step.kind === "password" && (
        <PasswordStep
          onSignedIn={(backend) => go({ kind: "code", backend })}
          onError={fail}
          error={error}
          onSubmit={() => setError(null)}
        />
      )}
      {step.kind === "code" && (
        <CodeStep
          backend={step.backend}
          onDone={onDone}
          onError={fail}
          onBack={() => go({ kind: "password" })}
          onEnrol={() => go({ kind: "enrol", backend: step.backend })}
          error={error}
        />
      )}
      {step.kind === "enrol" && (
        <EnrolStep
          backend={step.backend}
          onDone={() => go({ kind: "code", backend: step.backend })}
          onBack={() => go({ kind: "code", backend: step.backend })}
          onError={fail}
          error={error}
        />
      )}
    </div>
  );
}

function PasswordStep({
  onSignedIn,
  onError,
  onSubmit,
  error,
}: {
  onSignedIn: (backend: BackendTokens) => void;
  onError: (e: unknown) => void;
  onSubmit: () => void;
  error: string | null;
}) {
  const { t } = useAuthI18n();
  const [showPassword, setShowPassword] = useState(false);
  const passwordId = useId();
  const { register, handleSubmit, formState } = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema) });
  const submit = handleSubmit(async ({ email, password }) => {
    onSubmit();
    try {
      onSignedIn(await backendAuth.login(email, password));
    } catch (e) {
      onError(e);
    }
  });
  return (
    <form onSubmit={submit} className="grid gap-5">
      <Label>
        {t("auth.email")}
        <Input type="email" autoComplete="username" {...register("email")} />
      </Label>
      {/* The label points at the field instead of wrapping it, so the toggle's name stays out of
          the field's accessible name. */}
      <div className="grid gap-1.5">
        <Label htmlFor={passwordId}>{t("auth.password")}</Label>
        <div className="relative">
          <Input
            id={passwordId}
            type={showPassword ? "text" : "password"}
            autoComplete="current-password"
            className="pr-11"
            {...register("password")}
          />
          <button
            type="button"
            aria-controls={passwordId}
            aria-pressed={showPassword}
            aria-label={showPassword ? t("auth.hidePassword") : t("auth.showPassword")}
            onClick={() => setShowPassword((s) => !s)}
            className="absolute inset-y-0 right-1 my-auto grid size-8 place-items-center rounded-nested text-muted hover:bg-hover hover:text-ink [&_svg]:size-4"
          >
            {showPassword ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
          </button>
        </div>
      </div>
      <FormAlert text={error} />
      <Button type="submit" variant="primary" size="lg" className="w-full" disabled={formState.isSubmitting}>
        {t("auth.submit")}
      </Button>
    </form>
  );
}

function CodeStep({
  backend,
  onDone,
  onError,
  onBack,
  onEnrol,
  error,
}: {
  backend: BackendTokens;
  onDone: () => void;
  onError: (e: unknown) => void;
  onBack: () => void;
  onEnrol: () => void;
  error: string | null;
}) {
  const { t } = useAuthI18n();
  const { start } = useAuth();
  const [recovery, setRecovery] = useState(false);
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const staff = await identity.session(backend.access_token, recovery ? value.trim() : value);
      start(sessionFrom(staff, backend, Date.now()));
      onDone();
    } catch (err) {
      onError(err);
      setValue("");
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit} className="grid gap-5">
      <p className="m-0 text-sm text-muted">{recovery ? t("auth.recoveryHint") : t("auth.codeHint")}</p>
      <CodeField
        key={String(recovery)}
        label={recovery ? t("auth.recoveryCode") : t("auth.code")}
        recovery={recovery}
        value={value}
        onChange={setValue}
      />
      <FormAlert text={error} />
      <Button type="submit" variant="primary" size="lg" className="w-full" disabled={busy}>
        {t("auth.verify")}
      </Button>
      <div className="flex flex-wrap justify-between gap-2 text-sm">
        <button type="button" className="text-muted hover:text-ink" onClick={onBack}>
          {t("auth.back")}
        </button>
        <button
          type="button"
          className="text-muted hover:text-ink"
          onClick={() => {
            setRecovery((r) => !r);
            setValue("");
          }}
        >
          {recovery ? t("auth.useCode") : t("auth.useRecovery")}
        </button>
        <button type="button" className="text-muted hover:text-ink" onClick={onEnrol}>
          {t("auth.enrol")}
        </button>
      </div>
    </form>
  );
}
