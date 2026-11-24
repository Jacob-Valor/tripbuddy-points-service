import { createContext, type ReactNode, useCallback, useContext, useEffect, useState } from "react";
import { backendAuth } from "../../lib/api/backend-client";
import { ApiError } from "../../lib/api/errors";
import { setTokenSource } from "../../lib/api/points-client";
import { can, claimsOf, loadSession, type Permission, refreshDelay, type Session, saveSession } from "./session";

export type Auth = {
  session: Session | null;
  signIn: (email: string, password: string) => Promise<void>;
  signOut: () => void;
};

const Ctx = createContext<Auth | null>(null);

// toSession turns a backend login plus a staff token into the dashboard session.
function toSession(
  staff: { access_token: string; expires_in: number },
  backend: { access_token: string; refresh_token: string },
): Session {
  const c = claimsOf(staff.access_token);
  return {
    staffToken: staff.access_token,
    staffExpiresAt: Date.now() + staff.expires_in * 1000,
    backendAccess: backend.access_token,
    backendRefresh: backend.refresh_token,
    subject: c.sub,
    permissions: c.bp,
  };
}

export function SessionProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<Session | null>(loadSession);

  const update = useCallback((s: Session | null) => {
    saveSession(s);
    setSession(s);
  }, []);

  useEffect(() => setTokenSource(() => session?.staffToken ?? null), [session]);

  const signIn = useCallback(
    async (email: string, password: string) => {
      const backend = await backendAuth.login(email, password);
      update(toSession(await backendAuth.staffToken(backend.access_token), backend));
    },
    [update],
  );

  const signOut = useCallback(() => update(null), [update]);

  // Renew a minute before the staff token ends; refresh the backend login first when it expired.
  // Any failure signs out: a removed permission must stop working within one staff token's life.
  useEffect(() => {
    if (!session) return;
    const timer = setTimeout(
      async () => {
        try {
          let backend = { access_token: session.backendAccess, refresh_token: session.backendRefresh };
          let staff: { access_token: string; expires_in: number };
          try {
            staff = await backendAuth.staffToken(backend.access_token);
          } catch (e) {
            if (!(e instanceof ApiError) || e.status !== 401) throw e;
            backend = await backendAuth.refresh(backend.refresh_token);
            staff = await backendAuth.staffToken(backend.access_token);
          }
          update(toSession(staff, backend));
        } catch {
          update(null);
        }
      },
      refreshDelay(session, Date.now()),
    );
    return () => clearTimeout(timer);
  }, [session, update]);

  return <Ctx.Provider value={{ session, signIn, signOut }}>{children}</Ctx.Provider>;
}

export function useAuth(): Auth {
  const v = useContext(Ctx);
  if (!v) throw new Error("useAuth outside SessionProvider");
  return v;
}

// Whether the signed-in staff member holds a permission: the one way a component asks (the staff API checks every call anyway).
export function useCan(perm: Permission): boolean {
  return can(useAuth().session, perm);
}
