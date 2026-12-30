import type { Result } from "./models";
type Quote = Result<"P178">;
type Breakdown = Result<"P179">;
function sameCharges(a: Quote, b: Breakdown | Quote) {
  const fields = [
    "gross_minor",
    "tax_minor",
    "total_minor",
    "interval",
    "estimated",
    "currency",
    "unit_count",
    "property_count",
    "formula",
  ] as const;
  return (
    fields.every((k) => a[k] != null && a[k] === b[k]) &&
    [a.gross_minor, a.tax_minor, a.total_minor].every(Number.isSafeInteger) &&
    !!a.lines?.length &&
    a.lines.length === b.lines?.length &&
    a.lines.every((x, i) => {
      const y = b.lines?.[i];
      return (
        y &&
        x.kind === y.kind &&
        x.description === y.description &&
        x.quantity === y.quantity &&
        x.tier_from === y.tier_from &&
        x.tier_to === y.tier_to &&
        Number.isSafeInteger(x.unit_amount_minor) &&
        x.unit_amount_minor === y.unit_amount_minor &&
        Number.isSafeInteger(x.amount_minor) &&
        x.amount_minor === y.amount_minor
      );
    })
  );
}
export function quoteMatches(a: Result<"P014">, q: Quote) {
  const expected = a.quote;
  if (
    !expected ||
    a.quote_id !== q.id ||
    a.source !== q.source ||
    a.source_party_id !== q.source_party_id ||
    a.profile_id !== q.profile_id ||
    a.manager_owner_type !== q.manager_owner_type ||
    a.manager_owner_id !== q.manager_owner_id
  )
    return false;
  const fields = [
    "id",
    "state",
    "source",
    "source_party_id",
    "profile_id",
    "manager_owner_type",
    "manager_owner_id",
    "scope_digest",
    "price_book_version_id",
    "package_version_id",
    "term_months",
    "billing_start",
  ] as const;
  return (
    fields.every((k) => q[k] != null && q[k] === expected[k]) &&
    sameCharges(q, expected)
  );
}
export function chargesMatch(q: Quote, b: Breakdown) {
  return q.id === b.quote_id && sameCharges(q, b);
}
