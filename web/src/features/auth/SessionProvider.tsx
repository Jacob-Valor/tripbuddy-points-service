import { createContext, type ReactNode, useCallback, useContext, useEffect, useRef, useState } from "react";
import { can, loadSession, type Permission, refreshDelay, type Session, saveSession } from "./session";
import { renew } from "./staff-pass";

export type Auth = {
  session: Session | null;
  // Opens the session a finished sign-in made (staff-pass.ts sessionFrom).
  start: (s: Session) => void;
  // Proves the authenticator code again; identity answers with a pass carrying a fresh auth_time.
  stepUp: (code: string) => Promise<void>;
  signOut: () => void;
};

const Ctx = createContext<Auth | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<Session | null>(loadSession);
  // The latest session for callbacks that outlive a render (the renewal timer, the step-up prompt).
  const current = useRef(session);
  // Renewal and step-up both spend the single-use refresh token, so they run one after the other;
  // spending one twice ends the session.
  const spending = useRef<Promise<unknown>>(Promise.resolve());

  const update = useCallback((s: Session | null) => {
    saveSession(s);
    current.current = s;
    setSession(s);
  }, []);

  // totpCode: a step-up; without it, a renewal.
  const spend = useCallback(
    (totpCode?: string): Promise<void> => {
      const run = spending.current.then(async () => {
        const s = current.current;
        // A sign-out while identity answers wins: nothing is saved into a closed session.
        const save = (next: Session) => {
          if (current.current) update(next);
        };
        if (s) save(await renew(s, totpCode, save));
      });
      spending.current = run.catch(() => undefined);
      return run;
    },
    [update],
  );

  // Any renewal failure signs out: a removed grant must stop working within one pass's life, and a
  // refresh token identity refused (spent, past the 12-hour cap, account blocked) cannot be retried.
  const renewOrSignOut = useCallback(() => spend().catch(() => update(null)), [spend, update]);

  // Identity has no staff sign-out (draft 3 §6.1), and the backend sign-in never had one here: the
  // tab forgets both; the staff refresh token ends at the 12-hour cap.
  const signOut = useCallback(() => update(null), [update]);

  useEffect(() => {
    if (!session) return;
    const timer = setTimeout(renewOrSignOut, refreshDelay(session, Date.now()));
    return () => clearTimeout(timer);
  }, [session, renewOrSignOut]);

  return <Ctx.Provider value={{ session, start: update, stepUp: spend, signOut }}>{children}</Ctx.Provider>;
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
