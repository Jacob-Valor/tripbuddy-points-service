import { describe, expect, test } from "bun:test";
import { ApiError } from "../lib/api/errors";
import { describeQueryError } from "./queryError";

describe("describeQueryError", () => {
  test("a refusal from the server shows its own message and offers no Retry", () => {
    expect(describeQueryError(new ApiError(404, "NOT_FOUND", "adjustment not found"))).toEqual({
      message: "NOT_FOUND: adjustment not found",
      retry: false,
    });
    expect(describeQueryError(new ApiError(403, "FORBIDDEN", "missing bp.read")).retry).toBe(false);
  });

  test("a server failure or no answer at all is the outage message, with Retry", () => {
    expect(describeQueryError(new ApiError(502, "HTTP_502", "Bad Gateway"))).toEqual({ message: null, retry: true });
    expect(describeQueryError(new TypeError("Load failed"))).toEqual({ message: null, retry: true });
  });
});
