import { createFileRoute, redirect, useNavigate } from "@tanstack/react-router";
import { SignInForm } from "../features/auth/components/SignInForm";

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
  const navigate = useNavigate();
  const { redirect: to } = Route.useSearch();
  return (
    <div className="grid min-h-dvh place-items-center p-4">
      <SignInForm onDone={() => navigate({ to: to ?? "/" })} />
    </div>
  );
}
