import { createPrivateKey, sign } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";

// Signs staff tokens with the dev key that the compose JWKS serves (scripts/test-keys.sh), so the
// real cmd/admin verifies them. Only tripbuddy-backend's login is stood in for: it has no
// staff-token endpoint yet (T4). Shaped as identity issues them (ID7, ID13): iss = the compose
// JWT_ISSUER, sid, amr with totp, auth_time now (fresh enough for step-up actions).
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

export async function signIn(page: Page, sub: string, bp: string[], opts: TokenOptions = {}): Promise<void> {
  const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
  await page.route("**/api/v1/auth/login", (r) =>
    r.fulfill(ok({ access_token: `backend-${sub}`, refresh_token: "r", expires_in: 3600, refresh_expires_in: 86400 })),
  );
  await page.route("**/api/v1/auth/staff-token", (r) =>
    r.fulfill(ok({ access_token: staffToken(sub, bp, opts), expires_in: 900 })),
  );
  await page.goto("/login");
  await page.getByLabel(/Email|ອີເມວ/).fill(`${sub}@tripbuddy.la`);
  await page.getByLabel(/^(Password|ລະຫັດຜ່ານ)$/).fill("dev-password");
  await page.getByRole("button", { name: /Sign in|ເຂົ້າສູ່ລະບົບ/ }).click();
}
