import { createPrivateKey, sign } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";

// Signs staff tokens with the dev key that the compose JWKS serves (scripts/test-keys.sh), so the
// real cmd/admin verifies them. Only identity is stood in for, in the browser: its sign-in routes
// answer as tripbuddy-auth does (internal/auth/session.go, mfa.go). Tokens are shaped as the
// identity design says (ID7, ID13): iss = the compose JWT_ISSUER, type access, bp, sid, amr with
// totp, auth_time (fresh enough for step-up actions unless authAgeSeconds says otherwise).
const kid = "2026-11-1";
const issuer = "https://identity.tripbuddy.test";
const keyFile = resolve(import.meta.dirname, `../../../docker/.test-keys/${kid}.pem`);

const b64 = (v: unknown) => Buffer.from(typeof v === "string" ? v : JSON.stringify(v)).toString("base64url");

// authAgeSeconds: how long ago the person signed in (auth_time); over STEP_UP_MAX_AGE [5 min] the
// server refuses step-up actions with STEP_UP_REQUIRED.
export type TokenOptions = { ttlSeconds?: number; authAgeSeconds?: number };

export function staffToken(sub: string, bp: string[], { ttlSeconds = 900, authAgeSeconds = 0 }: TokenOptions = {}): string {
  const now = Math.floor(Date.now() / 1000);
  const head = b64({ alg: "EdDSA", typ: "JWT", kid });
  const body = b64({
    iss: issuer,
    sub,
    type: "access",
    aud: ["points-dashboard"],
    bp,
    sid: `e2e-${sub}`,
    amr: ["pwd", "totp"],
    auth_time: now - authAgeSeconds,
    iat: now,
    exp: now + ttlSeconds,
  });
  const sig = sign(null, Buffer.from(`${head}.${body}`), createPrivateKey(readFileSync(keyFile)));
  return `${head}.${body}.${sig.toString("base64url")}`;
}

export const CODE = "123456";

const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });

// Identity's sign-in routes for one staff member. A step-up (the challenge route with a bearer
// token) makes every later refresh carry a fresh auth_time. Returns the identity paths called, in order.
export async function standInIdentity(page: Page, sub: string, bp: string[], opts: TokenOptions = {}): Promise<string[]> {
  const calls: string[] = [];
  let authAge = opts.authAgeSeconds;
  const tokens = () => ({
    access_token: staffToken(sub, bp, { ...opts, authAgeSeconds: authAge }),
    refresh_token: `refresh-${calls.length}`,
    token_type: "Bearer",
    expires_in: opts.ttlSeconds ?? 900,
    refresh_expires_in: 43200,
  });
  await page.route("**/api/v1/auth/**", (r) => {
    const path = new URL(r.request().url()).pathname;
    calls.push(path);
    const body = r.request().postDataJSON() as Record<string, string>;
    switch (path) {
      case "/api/v1/auth/login":
        return r.fulfill(ok({ mfa_required: true, challenge_id: `ch-${sub}`, enrolled: true, expires_in: 300 }));
      case "/api/v1/auth/mfa/totp/challenge":
        if (body.code !== CODE && !body.recovery_code)
          return r.fulfill({
            status: 401,
            contentType: "application/json",
            body: JSON.stringify({ success: false, error: { code: "MFA_INVALID", message: "Invalid authenticator code" } }),
          });
        if (!r.request().headers().authorization) return r.fulfill(ok(tokens()));
        authAge = 0;
        return r.fulfill(ok({ auth_time: new Date().toISOString(), valid_for_seconds: 300 }));
      case "/api/v1/auth/refresh":
        return r.fulfill(ok(tokens()));
      case "/api/v1/auth/logout":
        return r.fulfill(ok({ message: "Logged out successfully" }));
      default:
        return r.fulfill({ status: 404 });
    }
  });
  return calls;
}

// Signs in through the dashboard's own form: password, then the authenticator code.
export async function signIn(page: Page, sub: string, bp: string[], opts: TokenOptions = {}): Promise<string[]> {
  const calls = await standInIdentity(page, sub, bp, opts);
  await page.goto("/login");
  await page.getByLabel(/Email|ອີເມວ/).fill(`${sub}@tripbuddy.la`);
  await page.getByLabel(/^(Password|ລະຫັດຜ່ານ)$/).fill("dev-password");
  await page.getByRole("button", { name: /^(Sign in|ເຂົ້າສູ່ລະບົບ)$/ }).click();
  await page.getByLabel(/^(Authenticator code|ລະຫັດຢືນຢັນ)$/).fill(CODE);
  await page.getByRole("button", { name: /^(Verify|ຢືນຢັນ)$/ }).click();
  return calls;
}
