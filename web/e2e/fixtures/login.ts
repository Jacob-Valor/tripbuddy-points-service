import { createPrivateKey, sign } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { Page, Route } from "@playwright/test";

// Signs staff passes with the dev key that the compose JWKS serves (scripts/test-keys.sh), so the
// real cmd/admin verifies them. Only tripbuddy-backend's sign-in and identity's staff routes are
// stood in for, in the browser, as the ID26 design describes them (identity draft 3 §6.1): passes
// carry iss = the compose JWT_ISSUER, type access, bp, sid, amr with totp, auth_time (fresh enough
// for step-up actions unless authAgeSeconds says otherwise).
const kid = "2026-11-1";
const issuer = "https://identity.tripbuddy.test";
const keyFile = resolve(import.meta.dirname, `../../../docker/.test-keys/${kid}.pem`);

const b64 = (v: unknown) => Buffer.from(typeof v === "string" ? v : JSON.stringify(v)).toString("base64url");

// authAgeSeconds: how long ago the person proved their code (auth_time); over STEP_UP_MAX_AGE
// [5 min] the server refuses step-up actions with STEP_UP_REQUIRED.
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
export const RECOVERY = "abcd-efgh-ijkl";
export const ENROLMENT_CODE = "enrol-e2e";

// enrolled false: identity answers MFA_ENROLMENT_REQUIRED until the enrolment code is used.
// backendExpires: the backend token is refused (AUTHENTICATION_ERROR) once the session is open,
// as after its 120 minutes, until the dashboard refreshes it at the backend.
export type StandIn = TokenOptions & { enrolled?: boolean; backendExpires?: boolean };

const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
const refuse = (status: number, code: string) => ({
  status,
  contentType: "application/json",
  body: JSON.stringify({ success: false, error: { code, message: `stand-in ${code}` } }),
});

// Backend sign-in and identity's staff routes for one staff member. Identity checks the bearer
// backend token and spends each staff refresh token once, as the design says. Returns the paths
// called, in order.
export async function standIn(page: Page, sub: string, bp: string[], opts: StandIn = {}): Promise<string[]> {
  const calls: string[] = [];
  let authAge = opts.authAgeSeconds;
  let enrolled = opts.enrolled ?? true;
  let backend = 0;
  let liveBackend = "";
  let liveRefresh = "";
  const backendTokens = () => {
    backend++;
    liveBackend = `backend-${sub}-${backend}`;
    return { access_token: liveBackend, refresh_token: `backend-refresh-${backend}`, expires_in: 7200 };
  };
  const pass = () => {
    liveRefresh = `staff-refresh-${calls.length}`;
    return {
      access_token: staffToken(sub, bp, { ...opts, authAgeSeconds: authAge }),
      expires_in: opts.ttlSeconds ?? 900,
      refresh_token: liveRefresh,
      refresh_expires_in: 43200,
    };
  };
  const body = (r: Route) => r.request().postDataJSON() as Record<string, string>;

  await page.route("**/api/v1/auth/login", (r) => {
    calls.push("backend /login");
    return r.fulfill(ok(backendTokens()));
  });
  await page.route("**/api/v1/auth/refresh", (r) => {
    calls.push("backend /refresh");
    return r.fulfill(ok(backendTokens()));
  });
  await page.route("**/api/v1/auth/staff/**", (r) => {
    const path = new URL(r.request().url()).pathname.replace("/api/v1/auth/staff", "staff");
    calls.push(path);
    if (r.request().headers().authorization !== `Bearer ${liveBackend}`) return r.fulfill(refuse(401, "AUTHENTICATION_ERROR"));
    const b = body(r);
    const spends = path === "staff/refresh" || path === "staff/step-up";
    if (spends && b.refresh_token !== liveRefresh) return r.fulfill(refuse(401, "AUTH_REFRESH_TOKEN_INVALID"));
    if (b.audience !== undefined && b.audience !== "points-dashboard") return r.fulfill(refuse(422, "VALIDATION_ERROR"));
    switch (path) {
      case "staff/session":
        if (!enrolled) return r.fulfill(refuse(403, "MFA_ENROLMENT_REQUIRED"));
        if (b.totp_code !== CODE && b.totp_code !== RECOVERY) return r.fulfill(refuse(401, "MFA_INVALID"));
        if (opts.backendExpires) liveBackend = "expired";
        return r.fulfill(ok(pass()));
      case "staff/refresh":
        return r.fulfill(ok(pass()));
      case "staff/step-up":
        if (b.totp_code !== CODE) return r.fulfill(refuse(401, "MFA_INVALID"));
        authAge = 0;
        return r.fulfill(ok(pass()));
      case "staff/totp/enroll":
        if (b.enrollment_code !== ENROLMENT_CODE) return r.fulfill(refuse(400, "MFA_ENROLMENT_CODE_INVALID"));
        enrolled = true;
        return r.fulfill(
          ok({
            otpauth_uri: `otpauth://totp/TripBuddy:${sub}?secret=JBSWY3DPEHPK3PXP&issuer=TripBuddy`,
            recovery_codes: Array.from({ length: 10 }, (_, i) => `rc-${i}`),
          }),
        );
      default:
        return r.fulfill({ status: 404 });
    }
  });
  return calls;
}

// Signs in through the dashboard's own form: email and password, then the authenticator code.
export async function signIn(page: Page, sub: string, bp: string[], opts: StandIn = {}): Promise<string[]> {
  const calls = await standIn(page, sub, bp, opts);
  await page.goto("/login");
  await page.getByLabel(/Email|ອີເມວ/).fill(`${sub}@tripbuddy.la`);
  await page.getByLabel(/^(Password|ລະຫັດຜ່ານ)$/).fill("dev-password");
  await page.getByRole("button", { name: /^(Sign in|ເຂົ້າສູ່ລະບົບ)$/ }).click();
  await page.getByLabel(/^(Authenticator code|ລະຫັດຢືນຢັນ)$/).fill(CODE);
  await page.getByRole("button", { name: /^(Verify|ຢືນຢັນ)$/ }).click();
  return calls;
}
