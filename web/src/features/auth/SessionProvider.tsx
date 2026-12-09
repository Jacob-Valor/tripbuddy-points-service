import { createContext, type ReactNode, useCallback, useContext, useEffect, useRef, useState } from "react";
import { can, loadSession, type Permission, refreshDelay, type Session, saveSession } from "./session";
import { createSessionStore, type SessionWriter } from "./session-store";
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
  // The latest session for callbacks that outlive a render (the renewal timer, the step-up prompt),
  // and the generation that keeps an old identity answer out of a newer sign-in (session-store.ts).
  const [store] = useState(() =>
    createSessionStore(session, (s) => {
      saveSession(s);
      setSession(s);
    }),
  );
  // Renewal and step-up both spend the single-use refresh token, so they run one after the other;
  // spending one twice ends the session.
  const spending = useRef<Promise<unknown>>(Promise.resolve());

  // totpCode: a step-up; without it, a renewal. The writer is taken when the call is made, so a
  // call queued or in flight across a sign-out or a new sign-in writes nothing.
  const spend = useCallback(
    (totpCode?: string, w: SessionWriter = store.writer()): Promise<void> => {
      const run = spending.current.then(async () => {
        const s = store.current();
        if (s && w.live()) w.save(await renew(s, totpCode, w.save));
      });
      spending.current = run.catch(() => undefined);
      return run;
    },
    [store],
  );

  // Any renewal failure signs out: a removed grant must stop working within one pass's life, and a
  // refresh token identity refused (spent, past the 12-hour cap, account blocked) cannot be retried.
  const renewOrSignOut = useCallback(() => {
    const w = store.writer();
    return spend(undefined, w).catch(w.end);
  }, [store, spend]);

  const stepUp = useCallback((code: string) => spend(code), [spend]);

  // Identity has no staff sign-out (draft 3 §6.1), and the backend sign-in never had one here: the
  // tab forgets both; the staff refresh token ends at the 12-hour cap.
  const signOut = useCallback(() => store.replace(null), [store]);

  useEffect(() => {
    if (!session) return;
    const timer = setTimeout(renewOrSignOut, refreshDelay(session, Date.now()));
    return () => clearTimeout(timer);
  }, [session, renewOrSignOut]);

  return <Ctx.Provider value={{ session, start: store.replace, stepUp, signOut }}>{children}</Ctx.Provider>;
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
