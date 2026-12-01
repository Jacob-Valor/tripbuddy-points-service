import { describe, expect, test } from "bun:test";
import en from "../../locales/en.json";
import lo from "../../locales/lo.json";
import type { Translate } from "../i18n";
import { ApiError, errorText, isRefusal, readEnvelope } from "./errors";

const inEnglish: Translate = (k) => en[k];
const inLao: Translate = (k) => lo[k];

describe("errorText", () => {
  test("the server's other refusals show its code and message", () => {
    expect(errorText(new ApiError(403, "SAME_APPROVER", "a second person must approve"), inEnglish)).toBe(
      "SAME_APPROVER: a second person must approve",
    );
  });

  test("STEP_UP_REQUIRED asks for the authenticator code, not the server's words", () => {
    const e = new ApiError(403, "STEP_UP_REQUIRED", "server text");
    expect(errorText(e, inEnglish)).toBe("Confirm with your authenticator code and try again.");
    expect(errorText(e, inLao)).toBe(lo["auth.stepUpRequired"]);
  });

  test("MFA_REQUIRED asks to sign in again with the authenticator", () => {
    expect(errorText(new ApiError(403, "MFA_REQUIRED", "server text"), inEnglish)).toBe(en["auth.mfaRequired"]);
  });
});

const res = (status: number, body: string) => new Response(body, { status, statusText: "Bad Gateway" });
const failure = (p: Promise<unknown>): Promise<ApiError> =>
  p.then(
    () => {
      throw new Error("expected a failure");
    },
    (x: ApiError) => x,
  );

describe("readEnvelope", () => {
  test("a success envelope yields its data", async () => {
    expect(await readEnvelope(res(200, JSON.stringify({ success: true, data: { a: 1 } })))).toEqual({ a: 1 });
  });
  test("an error envelope keeps the server's status and code", async () => {
    const e = await failure(
      readEnvelope(res(401, JSON.stringify({ success: false, error: { code: "INVALID_CREDENTIALS", message: "no" } }))),
    );
    expect(e).toBeInstanceOf(ApiError);
    expect([e.status, e.code, e.message]).toEqual([401, "INVALID_CREDENTIALS", "no"]);
  });
  test("success: false on a 200 is still a failure", async () => {
    const e = await failure(readEnvelope(res(200, JSON.stringify({ success: false, error: { code: "X" } }))));
    expect([e.status, e.code]).toEqual([200, "X"]);
  });
  test("a non-JSON error page becomes HTTP_<status> with the status text", async () => {
    const e = await failure(readEnvelope(res(502, "<html>proxy</html>")));
    expect([e.status, e.code, e.message]).toEqual([502, "HTTP_502", "Bad Gateway"]);
  });
});

describe("isRefusal", () => {
  test("only a 4xx ApiError is a refusal; outages and client failures are not", () => {
    expect(isRefusal(new ApiError(400, "X", ""))).toBe(true);
    expect(isRefusal(new ApiError(429, "X", ""))).toBe(true);
    expect(isRefusal(new ApiError(500, "X", ""))).toBe(false);
    expect(isRefusal(new ApiError(0, "X", ""))).toBe(false);
    expect(isRefusal(new Error("x"))).toBe(false);
  });
});

test("errorText of a non-ApiError shows its message", () => {
  expect(errorText(new Error("network down"), inEnglish)).toBe("network down");
  expect(errorText("plain", inEnglish)).toBe("plain");
});
