import { createFileRoute, redirect, useNavigate } from "@tanstack/react-router";
import { z } from "zod";
import { SignInForm } from "../features/auth/components/SignInForm";

export const Route = createFileRoute("/login")({
  validateSearch: z.object({ redirect: z.string().startsWith("/").optional() }),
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
