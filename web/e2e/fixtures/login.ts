import { createPrivateKey, sign } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";

// Signs staff tokens with the dev key that the compose JWKS serves (scripts/test-keys.sh), so the
// real cmd/admin verifies them. Only tripbuddy-backend's login is stood in for: it has no
// staff-token endpoint yet (T4).
const keyFile = resolve(import.meta.dirname, "../../../docker/.test-keys/dev-1.pem");

const b64 = (v: unknown) => Buffer.from(typeof v === "string" ? v : JSON.stringify(v)).toString("base64url");

export function staffToken(sub: string, bp: string[], ttlSeconds = 900): string {
  const head = b64({ alg: "EdDSA", typ: "JWT", kid: "dev-1" });
  const body = b64({ sub, type: "access", aud: ["points-dashboard"], bp, exp: Math.floor(Date.now() / 1000) + ttlSeconds });
  const sig = sign(null, Buffer.from(`${head}.${body}`), createPrivateKey(readFileSync(keyFile)));
  return `${head}.${body}.${sig.toString("base64url")}`;
}

// signIn answers the backend's login and staff-token calls for one staff member, then submits the form.
export async function signIn(page: Page, sub: string, bp: string[]): Promise<void> {
  const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
  await page.route("**/api/v1/auth/login", (r) =>
    r.fulfill(ok({ access_token: `backend-${sub}`, refresh_token: "r", expires_in: 3600, refresh_expires_in: 86400 })),
  );
  await page.route("**/api/v1/auth/staff-token", (r) => r.fulfill(ok({ access_token: staffToken(sub, bp), expires_in: 900 })));
  await page.goto("/login");
  await page.getByLabel(/Email|ອີເມວ/).fill(`${sub}@tripbuddy.la`);
  await page.getByLabel(/^(Password|ລະຫັດຜ່ານ)$/).fill("dev-password");
  await page.getByRole("button", { name: /Sign in|ເຂົ້າສູ່ລະບົບ/ }).click();
}
