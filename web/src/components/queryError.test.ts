import { describe, expect, test } from "bun:test";
import { ApiError } from "../lib/api/errors";
import type { Translate } from "../lib/i18n";
import en from "../locales/en.json";
import { describeQueryError } from "./queryError";

const t: Translate = (k) => en[k];

describe("describeQueryError", () => {
  test("a refusal from the server shows its own message and offers no Retry", () => {
    expect(describeQueryError(new ApiError(404, "NOT_FOUND", "adjustment not found"), t)).toEqual({
      message: "NOT_FOUND: adjustment not found",
      retry: false,
    });
  });

  test("a server failure or no answer at all is the outage message, with Retry", () => {
    expect(describeQueryError(new ApiError(502, "HTTP_502", "Bad Gateway"), t)).toEqual({ message: null, retry: true });
    expect(describeQueryError(new TypeError("Load failed"), t)).toEqual({ message: null, retry: true });
  });

  test("MFA_REQUIRED on a read asks for the authenticator, in the staff member's language", () => {
    expect(describeQueryError(new ApiError(403, "MFA_REQUIRED", "x"), t)).toEqual({
      message: en["auth.mfaRequired"],
      retry: false,
    });
  });
});
