import { describe, expect, test } from "bun:test";
import { ApiError } from "../../lib/api/errors";
import type { I18nKey } from "../../lib/i18n";
import mainEn from "../../locales/en.json";
import type { Session } from "../auth/session";
import { lineActions, lineCell, monthSpan, refusalText } from "./guarantee";
import type { GuaranteeKey } from "./i18n";
import en from "./locales/en.json";
import { parseGuaranteeSearch } from "./search";

const staff = (subject: string, permissions: string[], appUser = ""): Session => ({
  accessToken: "t",
  expiresAt: 0,
  refreshToken: "r",
  backendAccess: "b",
  backendRefresh: "br",
  subject,
  appUser,
  permissions,
});
const approver = staff("staff-a", ["bp.read", "bp.approve"]);
const t = (k: I18nKey | GuaranteeKey) => (en as Record<string, string>)[k] ?? (mainEn as Record<string, string>)[k] ?? k;

describe("lineActions", () => {
  test("a pending line of someone else: Approve and Exclude while the switch is on, only Exclude while off", () => {
    expect(lineActions({ outcome: "pending", user_id: "u_1" }, true, approver)).toEqual(["approve", "exclude"]);
    expect(lineActions({ outcome: "pending", user_id: "u_1" }, false, approver)).toEqual(["exclude"]);
  });

  test("never on the caller's own line, by sub or by app_sub", () => {
    expect(lineActions({ outcome: "pending", user_id: "staff-a" }, true, approver)).toEqual([]);
    expect(lineActions({ outcome: "pending", user_id: "u_9" }, true, staff("staff-a", ["bp.approve"], "u_9"))).toEqual([]);
  });

  test("nothing without bp.approve, without a session, or on a decided or final line", () => {
    expect(lineActions({ outcome: "pending", user_id: "u_1" }, true, staff("staff-r", ["bp.read"]))).toEqual([]);
    expect(lineActions({ outcome: "pending", user_id: "u_1" }, true, null)).toEqual([]);
    for (const outcome of ["approved", "excluded", "too_few_posts", "earned_enough", "not_eligible", "guarantee_off"] as const) {
      expect(lineActions({ outcome, user_id: "u_1" }, true, approver)).toEqual([]);
    }
  });
});

describe("lineCell", () => {
  test("a dialog left open keeps its cell, without buttons, after the re-read finds the line decided", () => {
    expect(lineCell({ outcome: "pending", user_id: "u_1" }, true, approver, true)).toEqual(["approve", "exclude"]);
    expect(lineCell({ outcome: "excluded", user_id: "u_1" }, true, approver, true)).toEqual([]);
    expect(lineCell({ outcome: "approved", user_id: "u_1" }, false, approver, true)).toEqual([]);
    expect(lineCell({ outcome: "excluded", user_id: "u_1" }, true, approver, false)).toBe("none");
  });

  test("closed: the buttons of a pending line, the note on the caller's own, nothing otherwise", () => {
    expect(lineCell({ outcome: "pending", user_id: "u_1" }, false, approver, false)).toEqual(["exclude"]);
    expect(lineCell({ outcome: "pending", user_id: "staff-a" }, true, approver, false)).toBe("own");
    expect(lineCell({ outcome: "pending", user_id: "staff-r" }, true, staff("staff-r", ["bp.read"]), false)).toBe("own");
    expect(lineCell({ outcome: "approved", user_id: "staff-a" }, true, approver, false)).toBe("none");
    expect(lineCell({ outcome: "pending", user_id: "u_1" }, true, staff("staff-r", ["bp.read"]), false)).toBe("none");
  });
});

describe("refusalText", () => {
  test("each guarantee refusal keeps the server's words and says what it means here", () => {
    const cases: [number, string, GuaranteeKey][] = [
      [409, "GUARANTEE_LINE_DECIDED", "gua.hint.decided"],
      [403, "SELF_ADJUSTMENT", "gua.hint.self"],
      [409, "GUARANTEE_OFF", "gua.hint.off"],
      [409, "GUARANTEE_LIMIT", "gua.hint.limit"],
    ];
    for (const [status, code, hint] of cases) {
      expect(refusalText(new ApiError(status, code, "server words"), t)).toBe(`${code}: server words — ${en[hint]}`);
    }
  });

  test("STEP_UP_REQUIRED asks for the authenticator code; other refusals are the server's words alone", () => {
    expect(refusalText(new ApiError(403, "STEP_UP_REQUIRED", "server words"), t)).toBe(
      "Confirm with your authenticator code and try again.",
    );
    expect(refusalText(new ApiError(404, "NOT_FOUND", "guarantee line not found"), t)).toBe(
      "NOT_FOUND: guarantee line not found",
    );
  });
});

test("monthSpan: first to last guarantee month, one month alone, none as null", () => {
  expect(monthSpan(["2027-01", "2027-02", "2027-03", "2027-04", "2027-05", "2027-06"])).toBe("2027-01 – 2027-06");
  expect(monthSpan(["2027-06"])).toBe("2027-06");
  expect(monthSpan([])).toBeNull();
});

test("the address bar keeps only a real month", () => {
  expect(parseGuaranteeSearch({ month: "2027-01" })).toEqual({ month: "2027-01" });
  expect(parseGuaranteeSearch({ month: "2027-13" })).toEqual({});
  expect(parseGuaranteeSearch({ month: "2027-1" })).toEqual({});
  expect(parseGuaranteeSearch({})).toEqual({});
});
