import { describe, expect, test } from "bun:test";
import type { Session } from "./session";
import { createSessionStore } from "./session-store";

const as = (subject: string, accessToken = `pass-${subject}`): Session => ({
  accessToken,
  expiresAt: 0,
  refreshToken: `r-${subject}`,
  backendAccess: `b-${subject}`,
  backendRefresh: `br-${subject}`,
  subject,
  appUser: "",
  permissions: ["bp.read"],
});

function store(initial: Session | null) {
  const persisted: (Session | null)[] = [];
  return { s: createSessionStore(initial, (x) => persisted.push(x)), persisted };
}

describe("session store", () => {
  test("in-flight renewal, sign-out, new sign-in, old renewal returns: the new session is kept", () => {
    const { s, persisted } = store(as("staff-a"));
    const old = s.writer();
    s.replace(null);
    s.replace(as("staff-b"));
    old.save(as("staff-a", "pass-a-2"));
    old.end();
    expect(s.current()?.subject).toBe("staff-b");
    expect(persisted.map((x) => x?.subject ?? null)).toEqual([null, "staff-b"]);
  });

  test("a renewal or step-up saves into the session it started in", () => {
    const { s } = store(as("staff-a"));
    const w = s.writer();
    w.save(as("staff-a", "pass-a-2"));
    w.save(as("staff-a", "pass-a-3"));
    expect(s.current()?.accessToken).toBe("pass-a-3");
    expect(w.live()).toBe(true);
  });

  test("a failed renewal signs out its own session, and nothing it started saves afterwards", () => {
    const { s } = store(as("staff-a"));
    const w = s.writer();
    w.end();
    expect(s.current()).toBeNull();
    w.save(as("staff-a", "pass-a-2"));
    expect(s.current()).toBeNull();
    expect(w.live()).toBe(false);
  });

  test("an answer that comes back after a plain sign-out saves nothing", () => {
    const { s } = store(as("staff-a"));
    const w = s.writer();
    s.replace(null);
    w.save(as("staff-a", "pass-a-2"));
    expect(s.current()).toBeNull();
  });
});
