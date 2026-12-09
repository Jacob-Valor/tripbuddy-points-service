import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { Suspense } from "react";
import type { Auth } from "../features/auth/SessionProvider";
import { lazyOptional } from "../lib/lazy";

export type RouterContext = { auth: Auth; queryClient: QueryClient };

// sonner stays out of the first screen; a toast raised before it loads is shown once it mounts.
// A failed chunk means no toasts, never the error screen.
const Toaster = lazyOptional(() => import("../components/ui/sonner").then((m) => m.Toaster));

export const Route = createRootRouteWithContext<RouterContext>()({
  component: () => (
    <>
      <Outlet />
      <Suspense>
        <Toaster />
      </Suspense>
    </>
  ),
  notFoundComponent: () => <p className="p-6">404</p>,
});
