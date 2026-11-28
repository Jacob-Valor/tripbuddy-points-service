import { createFileRoute, redirect, useNavigate } from "@tanstack/react-router";
import { EnvStrip } from "../components/shell/EnvStrip";
import { LoginBackground } from "../features/auth/components/LoginBackground";
import { SignInForm } from "../features/auth/components/SignInForm";
import { useI18n } from "../lib/i18n";

// Only a path on this site: "//host" would leave it (open redirect). Plain code keeps zod out of
// the first screen.
export function safeRedirect(v: unknown): string | undefined {
  return typeof v === "string" && v.startsWith("/") && !v.startsWith("//") && !v.startsWith("/\\") ? v : undefined;
}

export const Route = createFileRoute("/login")({
  validateSearch: (s: Record<string, unknown>): { redirect?: string } => ({ redirect: safeRedirect(s.redirect) }),
  beforeLoad: ({ context, search }) => {
    if (context.auth.session) throw redirect({ to: search.redirect ?? "/" });
  },
  component: Login,
});

function Login() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const { redirect: to } = Route.useSearch();
  return (
    <div className="flex min-h-dvh flex-col">
      <EnvStrip />
      <main className="relative isolate grid flex-1 place-content-center justify-items-center gap-4 overflow-hidden p-4">
        <LoginBackground />
        <SignInForm onDone={() => navigate({ to: to ?? "/" })} />
        <p className="m-0 text-center text-xs text-muted">{t("auth.staffOnly")}</p>
      </main>
    </div>
  );
}
