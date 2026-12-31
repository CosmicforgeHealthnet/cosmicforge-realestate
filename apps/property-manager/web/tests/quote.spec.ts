import { test, expect } from "@playwright/test";
import { quoteMatches, chargesMatch } from "../src/quote";
import type { Result } from "../src/models";

test("Independent quote readbacks must bind the same parties, scope, versions and charges", () => {
  const identity = {
    source: "OWNER",
    source_party_id: "principal",
    profile_id: "practice",
    manager_owner_type: "ACCOUNT",
    manager_owner_id: "actor",
  };
  const charges = {
    gross_minor: 100,
    tax_minor: 1,
    total_minor: 101,
    currency: "NGN",
    interval: "MONTHLY",
    estimated: false,
    unit_count: 1,
    property_count: 1,
    formula: "fixed",
    lines: [
      {
        amount_minor: 100,
        unit_amount_minor: 100,
        quantity: 1,
        description: "Monthly",
        kind: "UNIT",
      },
    ],
  };
  const q: Result<"P178"> = {
    ...identity,
    ...charges,
    id: "quote",
    package_id: "service",
    scope_digest: "terms",
    price_book_id: "book",
    price_book_version_id: "price",
    package_version_id: "version",
    term_months: 6,
    billing_start: "2027-01-01",
    state: "ACCEPTED",
    scope: null,
    addons: null,
    created_at: "2026-12-01",
    expires_at: "2026-12-04",
  };
  const a: Result<"P014"> = {
    ...identity,
    quote: q,
    quote_id: q.id,
    id: "request",
    state: "REQUESTED",
    created_at: "2026-12-02",
    expires_at: "2026-12-09",
    version: 1,
    agreement_id: null,
    reason: null,
  };
  const b = { ...charges, quote_id: q.id };
  expect(quoteMatches(a, q)).toBe(true);
  expect(chargesMatch(q, b)).toBe(true);
  for (const change of [
    { source_party_id: "other" },
    { manager_owner_type: "FIRM" },
    { quote_id: "prior" },
  ])
    expect(quoteMatches({ ...a, ...change }, q)).toBe(false);
  for (const change of [
    { scope_digest: "new" },
    { total_minor: 102 },
    { price_book_version_id: "other" },
    { term_months: 9 },
  ])
    expect(quoteMatches(a, { ...q, ...change })).toBe(false);
  for (const change of [
    { quote_id: "other" },
    { lines: [] },
    { tax_minor: 0 },
    { lines: [{ ...charges.lines[0], quantity: 2 }] },
  ])
    expect(chargesMatch(q, { ...b, ...change })).toBe(false);
});
