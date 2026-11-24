import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { ApiError } from "../../../lib/api/errors";
import { useI18n } from "../../../lib/i18n";
import { useAuth } from "../SessionProvider";

const schema = z.object({ email: z.email(), password: z.string().min(1) });

export function SignInForm({ onDone }: { onDone: () => void }) {
  const { t } = useI18n();
  const { signIn } = useAuth();
  const [error, setError] = useState<string | null>(null);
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
    <form onSubmit={submit} className="grid w-full max-w-sm gap-4 rounded-card border border-line bg-surface p-6">
      <h1 className="text-lg font-semibold">{t("auth.title")}</h1>
      <Label>
        {t("auth.email")}
        <Input type="email" autoComplete="username" {...register("email")} />
      </Label>
      <Label>
        {t("auth.password")}
        <Input type="password" autoComplete="current-password" {...register("password")} />
      </Label>
      {error && (
        <p role="alert" className="text-sm text-red">
          {error}
        </p>
      )}
      <Button type="submit" variant="primary" size="lg" disabled={formState.isSubmitting}>
        {t("auth.submit")}
      </Button>
    </form>
  );
}
