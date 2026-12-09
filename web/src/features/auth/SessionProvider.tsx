import { createContext, type ReactNode, useCallback, useContext, useEffect, useRef, useState } from "react";
import { identity, type Tokens } from "../../lib/api/identity-client";
import { can, loadSession, type Permission, refreshDelay, type Session, saveSession, sessionFrom } from "./session";

export type Auth = {
  session: Session | null;
  // Opens the session from the tokens of a finished sign-in (the authenticator step).
  start: (tokens: Tokens) => void;
  // Proves the authenticator code again for this session and renews the token, which then carries it.
  stepUp: (code: string) => Promise<void>;
  signOut: () => void;
};

const Ctx = createContext<Auth | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<Session | null>(loadSession);
  // The latest session for callbacks that outlive a render (the renewal timer, the step-up prompt).
  const current = useRef(session);
  // One renewal at a time: a refresh token is single use, and spending it twice ends the session.
  const renewing = useRef<Promise<void> | null>(null);

  const update = useCallback((s: Session | null) => {
    saveSession(s);
    current.current = s;
    setSession(s);
  }, []);

  const start = useCallback((tokens: Tokens) => update(sessionFrom(tokens, Date.now())), [update]);

  // Any failure signs out: a removed permission must stop working within one token's life, and a
  // refresh token identity refused (spent, past the 12-hour cap, account blocked) cannot be retried.
  const renew = useCallback((): Promise<void> => {
    renewing.current ??= (async () => {
      const s = current.current;
      if (!s) return;
      try {
        update(sessionFrom(await identity.refresh(s.refreshToken), Date.now()));
      } catch {
        update(null);
      }
    })().finally(() => {
      renewing.current = null;
    });
    return renewing.current;
  }, [update]);

  const stepUp = useCallback(
    async (code: string) => {
      const s = current.current;
      if (!s) return;
      await identity.stepUp(s.accessToken, code);
      await renew();
    },
    [renew],
  );

  const signOut = useCallback(() => {
    const s = current.current;
    update(null);
    // Ends the session at identity too, so its refresh token is dead; the screen has already signed out either way.
    if (s) identity.logout(s.accessToken).catch(() => undefined);
  }, [update]);

  useEffect(() => {
    if (!session) return;
    const timer = setTimeout(renew, refreshDelay(session, Date.now()));
    return () => clearTimeout(timer);
  }, [session, renew]);

  return <Ctx.Provider value={{ session, start, stepUp, signOut }}>{children}</Ctx.Provider>;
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
