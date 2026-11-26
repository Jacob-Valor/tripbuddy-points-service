import { describe, expect, test } from "bun:test";
import en from "../../locales/en.json";
import lo from "../../locales/lo.json";
import type { Translate } from "../i18n";
import { ApiError, errorText } from "./errors";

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
