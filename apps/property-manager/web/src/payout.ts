import type { Result } from "./models";
type Receipt = Result<"P165">;
type Terms = Pick<
  Receipt,
  "obligation_id" | "beneficiary_id" | "line_id" | "amount_minor" | "currency"
>;

// Processing may advance while reading the request back. Compare immutable
// terms and revision, leaving status to the authoritative history.
export function matchesPayout(
  receipt: Receipt,
  page: Result<"P164">,
  expected: Terms,
) {
  const [row] = page.items;
  if (
    !row ||
    page.has_more ||
    page.items.length !== 1 ||
    !receipt.id ||
    row.id !== receipt.id ||
    !(row.version >= receipt.version && receipt.version > 0)
  )
    return false;
  if (row.version === receipt.version && row.state !== receipt.state)
    return false;
  return (
    Number.isSafeInteger(expected.amount_minor) &&
    expected.amount_minor > 0 &&
    (Object.keys(expected) as (keyof Terms)[]).every(
      (k) =>
        !!expected[k] && row[k] === expected[k] && receipt[k] === expected[k],
    )
  );
}
