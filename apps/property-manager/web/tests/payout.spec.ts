import { test, expect } from "@playwright/test";
import { matchesPayout } from "../src/payout";
import type { Result } from "../src/models";
test("Payout request must agree with the selected fee, wallet and subsequent readback", () => {
  const terms = {
    beneficiary_id: "wallet",
    line_id: "allocation",
    obligation_id: "fee",
    currency: "NGN",
    amount_minor: 12000,
  };
  const receipt: Result<"P165"> = {
    ...terms,
    version: 1,
    id: "request",
    state: "PENDING_APPROVAL",
    payout_ref: null,
    created_at: "2027-01-01T00:00:00Z",
    approval_id: null,
    reason_code: null,
  };
  const check = (patch: Partial<typeof receipt>) =>
    matchesPayout(
      receipt,
      { has_more: false, items: [{ ...receipt, ...patch }] },
      terms,
    );
  expect(check({})).toBe(true);
  expect(check({ state: "APPROVED", version: 2 })).toBe(true);
  for (const change of [
    { id: "other" },
    { beneficiary_id: "other" },
    { line_id: "other" },
    { obligation_id: "other" },
    { currency: "USD" },
    { amount_minor: 0 },
    { version: 0 },
    { state: "PAID" },
  ] as Partial<typeof receipt>[])
    expect(check(change)).toBe(false);
  expect(matchesPayout(receipt, { has_more: false, items: [] }, terms)).toBe(
    false,
  );
  expect(
    matchesPayout(
      receipt,
      { has_more: false, items: [receipt] },
      { ...terms, amount_minor: 11000 },
    ),
  ).toBe(false);
});
