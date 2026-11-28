import { createFileRoute, redirect } from "@tanstack/react-router";
import { AppShell } from "../components/AppShell";
import { meQuery } from "../features/auth/me";
import { can } from "../features/auth/session";

export const Route = createFileRoute("/_staff")({
  beforeLoad: ({ context, location }) => {
    if (!context.auth.session) throw redirect({ to: "/login", search: { redirect: location.href } });
  },
  // Warm the server's policy (/me) for screens that quote it; never waited for, and a failure is
  // the screen's to show (it needs bp.read, like the screens that use it).
  loader: ({ context }) => {
    if (can(context.auth.session, "bp.read")) void context.queryClient.prefetchQuery(meQuery);
  },
  component: AppShell,
});
