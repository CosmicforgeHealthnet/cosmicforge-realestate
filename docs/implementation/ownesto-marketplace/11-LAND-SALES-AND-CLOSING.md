# Land, sales and closing

A company may look for a partner for its land (`accepts_joint_venture` in the offer). Then a customer can send
`POST /joint-ventures`: what they bring and what they propose. It opens a land matter at the company with no
price and no contract; other land answers `409 JOINT_VENTURE_NOT_OFFERED`.

1. `POST /purchase-offers` for a home, a building or land; `POST /letters-of-intent` for a
   commercial or land lease; `POST /reservations` for an off-plan unit. The buyer names the
   way of paying and conditions. Two buyers cannot reserve one unit.
2. The owner side answers; every version stays.
3. Due diligence: the buyer appoints their own surveyor or lawyer under
   `/professional-services`. A professional who works for the seller is refused as a conflict.
   The seller shares files for this deal only; every opening is recorded and a withdrawn file
   closes at once.
4. Conditions, instalments and closing steps are records of the sale. Money for a purchase is
   released only after the conditions the policy names (survey, title, possession, closing).
5. After closing the purchase stands under `/acquisitions`, see
   [08](08-OWNERSHIP-AND-PROPERTY-CONTINUITY.md).

**Off-plan.** `GET /transactions/{id}/progress` compares the promised date with what the
developer expects now, shows certified stages and shared files. After a delay the buyer asks for
a remedy (`/remedies`); an answer that satisfies neither side goes to the platform.

**Financing.** The buyer may let the seller see one status per condition — pending, met, not
met — and nothing else of the financing.

**Words the services use.** "Documents reviewed" is the platform's or a professional's reading of
papers. "Officially registered" is said only for a recorded registration, which nobody here can
confirm electronically yet.
