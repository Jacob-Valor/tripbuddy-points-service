import type { Reward } from "./api";

// The server's vendor id shape (it is also a kill switch key part, redeem.vendor.<id>).
export const VENDOR_ID = /^[A-Za-z0-9_-]{1,64}$/;

// Hidden from now on: no new vouchers of it (issued ones stay valid).
export function rewardHidden(r: Pick<Reward, "hidden_from">, now: Date): boolean {
  return r.hidden_from != null && Date.parse(r.hidden_from) <= now.getTime();
}
