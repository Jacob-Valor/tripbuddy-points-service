import { createFileRoute, redirect } from "@tanstack/react-router";
import { AppShell } from "../components/AppShell";

export const Route = createFileRoute("/_staff")({
  beforeLoad: ({ context, location }) => {
    if (!context.auth.session) throw redirect({ to: "/login", search: { redirect: location.href } });
  },
  component: AppShell,
});
