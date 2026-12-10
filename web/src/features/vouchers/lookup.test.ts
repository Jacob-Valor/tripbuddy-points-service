import { describe, expect, test } from "bun:test";
import { normalizeCode, parseLookup } from "./lookup";

describe("parseLookup", () => {
  test("a typed backup code is read the vendor's way", () => {
    expect(parseLookup(" abcd-efgh-jk ")).toEqual({ kind: "code", code: "ABCDEFGHJK" });
    expect(parseLookup("o1il2345ab")).toEqual({ kind: "code", code: "01112345AB" });
  });
  test("ten digits are a code; # forces an id", () => {
    expect(parseLookup("0123456789")).toEqual({ kind: "code", code: "0123456789" });
    expect(parseLookup("#0123456789")).toEqual({ kind: "id", id: "123456789" });
  });
  test("short digits are a voucher id", () => {
    expect(parseLookup("42")).toEqual({ kind: "id", id: "42" });
    expect(parseLookup("#7")).toEqual({ kind: "id", id: "7" });
  });
  test("anything else is refused", () => {
    for (const s of ["", "0", "#0", "#", "abc", "ABCDEFGHJKU", "UUUUUUUUUU", "12.5", "-3"]) expect(parseLookup(s)).toBeNull();
  });
});

test("normalizeCode keeps the Crockford alphabet", () => {
  expect(normalizeCode("ab-cd ol")).toBe("ABCD01");
});
