import "./styles/index.css";
import { QueryClientProvider } from "@tanstack/react-query";
import { createRouter, RouterProvider } from "@tanstack/react-router";
import { StrictMode, useEffect, useRef } from "react";
import { createRoot } from "react-dom/client";
import { SessionProvider, useAuth } from "./features/auth/SessionProvider";
import { afterSessionChange } from "./features/auth/signout";
import { clearRecentWallets } from "./features/wallets/recent";
import { loadConfig } from "./lib/config";
import { I18nProvider, loadDict, savedLang } from "./lib/i18n";
import { queryClient } from "./lib/query-client";
import { routeTree } from "./routeTree.gen";

const router = createRouter({
  routeTree,
  context: { auth: undefined as never, queryClient },
  defaultPreload: "intent",
  scrollRestoration: true,
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}

function App() {
  const auth = useAuth();
  const had = useRef(auth.session !== null);
  // Runs after RouterProvider has the new context, so the re-run guards see the missing session.
  useEffect(() => {
    afterSessionChange(had.current, auth.session !== null, { queryClient, router, forget: clearRecentWallets });
    had.current = auth.session !== null;
  }, [auth.session]);
  return <RouterProvider router={router} context={{ auth, queryClient }} />;
}

const lang = savedLang(localStorage);
const [, dict] = await Promise.all([loadConfig(), loadDict(lang)]);
const root = document.getElementById("root");
if (!root) throw new Error("#root missing");
createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <I18nProvider lang={lang} dict={dict}>
        <SessionProvider>
          <App />
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>
  </StrictMode>,
);
