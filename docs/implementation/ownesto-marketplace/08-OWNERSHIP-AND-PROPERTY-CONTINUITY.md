# Ownership and continuity

## A purchase exists without an owner account

When a sale completes, Property Operations records an *acquisition*: seller's record, sale,
buyers with shares, and four separate questions — paid, possession, title documents reviewed,
officially registered. A receipt answers only the first.

At Marketplace the buyer names the co-buyers and shares, each co-buyer answers for themselves,
and the buyer asks for the review of the title documents. A purchase nobody recognises can be
disputed, which holds it.

## From Marketplace to Property Operations

1. The buyer opens an account in Property Operations, with any email address.
2. They link the two accounts by Ownesto ID and approve in both applications.
3. At Marketplace they agree to share the purchase (`POST /acquisitions/{id}/sharing-consents`).
4. Property Operations lists it (`GET /property-claims/candidates`). There is no way to ask
   about somebody else's purchase.
5. They claim it in a personal or company workspace. Their identity or the company is checked
   against the buyer named in the sale.
6. A reviewer decides. The property then moves with its parcels, buildings, units, technical
   papers and warranties, once. The seller's record is archived in the same transaction and
   their grants, listings and managers end.
7. The buyer receives a new property in the new registry, with the old number as an alias.

`REQUESTED → EVIDENCE_REQUIRED or UNDER_REVIEW → APPROVED → ATTACHED`, or `CONFLICT`,
`REJECTED`, `WITHDRAWN`, `EXPIRED`, `CONTESTED`. An interrupted handover continues in the
worker; asking again returns the same case.

## What never proves ownership

An email address, a phone number, an Ownesto ID, a link, a receipt, or a similar name or
address. A person's own purchase cannot enter a company workspace, and a company's purchase
cannot enter a personal one. The nominated buyer in the sale decides, not who paid.

## Joint owners

Each buyer sees the shares and answers, not the documents or contacts of the others. One claim
moves the property; the others hold their share in the record and claim their own access.

## Buildings

Finished buildings and units of a project are written into the property record once, keyed by
the project's unit. A project finished after the claim writes into the new record directly.
