import { zodResolver } from "@hookform/resolvers/zod";
import { Eye, EyeOff } from "lucide-react";
import { type FormEvent, useId, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { type Challenge, identity } from "../../../lib/api/identity-client";
import { useI18n } from "../../../lib/i18n";
import { identityError } from "../identity-errors";
import { useAuth } from "../SessionProvider";
import { Buddies } from "./Buddies";
import { CodeField } from "./CodeField";

const schema = z.object({ email: z.email(), password: z.string().min(1) });

// Identity's staff sign-in has two steps: the password opens a challenge, the authenticator code
// (or a recovery code) finishes it with the session's tokens. An account without an authenticator
// stays on the password step with what to do; enrolment itself happens outside this dashboard.
export function SignInForm({ onDone }: { onDone: () => void }) {
  const { t } = useI18n();
  const [challenge, setChallenge] = useState<Challenge | null>(null);
  const [error, setError] = useState<string | null>(null);
  const fail = (e: unknown) => {
    const r = identityError(e, t);
    setError(r.text);
    if (r.restart) setChallenge(null);
  };
  const opened = (c: Challenge) => {
    setError(c.enrolled ? null : t("auth.notEnrolled"));
    setChallenge(c.enrolled ? c : null);
  };
  return (
    <div className="grid w-[400px] max-w-[calc(100vw-2rem)] gap-5 rounded-card border border-line bg-surface p-8 shadow-pop max-[600px]:p-6">
      <Buddies />
      <div className="grid gap-1 text-center">
        <h1 className="m-0 text-2xl font-bold">{t("auth.heading")}</h1>
        <p className="m-0 text-base text-muted">{t("auth.title")}</p>
      </div>
      {challenge ? (
        <CodeStep
          challengeId={challenge.challenge_id}
          onDone={onDone}
          onError={fail}
          onBack={() => {
            setError(null);
            setChallenge(null);
          }}
          error={error}
        />
      ) : (
        <PasswordStep onChallenge={opened} onError={fail} error={error} onSubmit={() => setError(null)} />
      )}
    </div>
  );
}

function Alert({ text }: { text: string | null }) {
  return (
    text && (
      <p role="alert" className="text-sm text-red">
        {text}
      </p>
    )
  );
}

function PasswordStep({
  onChallenge,
  onError,
  onSubmit,
  error,
}: {
  onChallenge: (c: Challenge) => void;
  onError: (e: unknown) => void;
  onSubmit: () => void;
  error: string | null;
}) {
  const { t } = useI18n();
  const [showPassword, setShowPassword] = useState(false);
  const passwordId = useId();
  const { register, handleSubmit, formState } = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema) });
  const submit = handleSubmit(async ({ email, password }) => {
    onSubmit();
    try {
      onChallenge(await identity.login(email, password));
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
      <Alert text={error} />
      <Button type="submit" variant="primary" size="lg" className="w-full" disabled={formState.isSubmitting}>
        {t("auth.submit")}
      </Button>
    </form>
  );
}

function CodeStep({
  challengeId,
  onDone,
  onError,
  onBack,
  error,
}: {
  challengeId: string;
  onDone: () => void;
  onError: (e: unknown) => void;
  onBack: () => void;
  error: string | null;
}) {
  const { t } = useI18n();
  const { start } = useAuth();
  const [recovery, setRecovery] = useState(false);
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      start(await identity.verify(challengeId, recovery ? { recovery_code: value.trim() } : { code: value }));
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
      <Alert text={error} />
      <Button type="submit" variant="primary" size="lg" className="w-full" disabled={busy}>
        {t("auth.verify")}
      </Button>
      <div className="flex justify-between text-sm">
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
      </div>
    </form>
  );
}
