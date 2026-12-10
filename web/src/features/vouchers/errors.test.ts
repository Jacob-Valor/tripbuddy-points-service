import { expect, test } from "bun:test";
import { ApiError } from "../../lib/api/errors";
import { refundErrorText } from "./errors";

const t = (k: string) => `t:${k}`;

test("voucher refusals get the screen's words, others the server's", () => {
  const err = (code: string) => new ApiError(409, code, "server text");
  expect(refundErrorText(err("VOUCHER_CLOSED"), t)).toBe("t:vch.refund.voucherClosed");
  expect(refundErrorText(err("REFUND_ALREADY_REQUESTED"), t)).toBe("t:vch.refund.alreadyRequested");
  expect(refundErrorText(err("SAME_APPROVER"), t)).toBe("SAME_APPROVER: server text");
  expect(refundErrorText(err("STEP_UP_REQUIRED"), t)).toBe("t:auth.stepUpRequired");
});
