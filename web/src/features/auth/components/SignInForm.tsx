import { zodResolver } from "@hookform/resolvers/zod";
import { Eye, EyeOff } from "lucide-react";
import { useId, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { ApiError } from "../../../lib/api/errors";
import { useI18n } from "../../../lib/i18n";
import { useAuth } from "../SessionProvider";
import { Buddies } from "./Buddies";

const schema = z.object({ email: z.email(), password: z.string().min(1) });

export function SignInForm({ onDone }: { onDone: () => void }) {
  const { t } = useI18n();
  const { signIn } = useAuth();
  const [error, setError] = useState<string | null>(null);
  const [showPassword, setShowPassword] = useState(false);
  const passwordId = useId();
  const { register, handleSubmit, formState } = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema) });
  const submit = handleSubmit(async ({ email, password }) => {
    setError(null);
    try {
      await signIn(email, password);
      onDone();
    } catch (e) {
      const msg = e instanceof ApiError ? e.message : e instanceof Error ? e.message : String(e);
      setError(t("auth.failed", { message: msg }));
    }
  });
  return (
    <form
      onSubmit={submit}
      className="grid w-[400px] max-w-[calc(100vw-2rem)] gap-5 rounded-card border border-line bg-surface p-8 shadow-pop max-[600px]:p-6"
    >
      <Buddies />
      <div className="grid gap-1 text-center">
        <h1 className="m-0 text-2xl font-bold">{t("auth.heading")}</h1>
        <p className="m-0 text-base text-muted">{t("auth.title")}</p>
      </div>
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
      {error && (
        <p role="alert" className="text-sm text-red">
          {error}
        </p>
      )}
      <Button type="submit" variant="primary" size="lg" className="w-full" disabled={formState.isSubmitting}>
        {t("auth.submit")}
      </Button>
    </form>
  );
}
