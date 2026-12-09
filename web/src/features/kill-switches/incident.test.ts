import { expect, test } from "bun:test";
import { isOffIncident } from "./incident";

test("a switch staff turned off counts; one that is meant to start off does not", () => {
  expect(isOffIncident({ key: "redeem.all", off: true })).toBe(true);
  expect(isOffIncident({ key: "redeem.all", off: false })).toBe(false);
  expect(isOffIncident({ key: "ledger.funder_shadow", off: true })).toBe(false);
  expect(isOffIncident({ key: "ledger.funder_shadow", off: false })).toBe(false);
  expect(isOffIncident({ key: "creator.earn", off: true })).toBe(false);
  expect(isOffIncident({ key: "creator.guarantee", off: true })).toBe(false);
});
