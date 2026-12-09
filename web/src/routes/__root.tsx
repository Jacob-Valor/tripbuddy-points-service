import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { lazy, Suspense } from "react";
import type { Auth } from "../features/auth/SessionProvider";

export type RouterContext = { auth: Auth; queryClient: QueryClient };

// sonner stays out of the first screen; a toast raised before it loads is shown once it mounts.
const Toaster = lazy(() => import("../components/ui/sonner").then((m) => ({ default: m.Toaster })));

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
