# Specialist work and reports

## One engine, eleven disciplines

A case belongs to an active mandate, a service of the catalogue and one
discipline. The practitioner needs a current credential for that service and
jurisdiction. Each case keeps typed records with evidence, versions and a history.
`GET /cases/{id}` computes what is missing and what follows from the records; a
conclusion that contradicts them is refused.

| Step | Operation | Rule |
|---|---|---|
| Open | `POST /mandates/{id}/cases/{discipline}` | Service and discipline must match; a reinspection names the case before it |
| Record | `POST /cases/{id}/{records}` | The discipline checks every record; records that need proof name evidence |
| Client decision | an approval on the client's side | Cost, change and drawing approvals bind to the exact version |
| Conclude | `POST /cases/{id}/conclusion` | Refused while the records contradict it |
| Draft | `POST /mandates/{id}/reports` | Findings, method, assumptions, limitations and reliance |
| Freeze | `POST /reports/{id}/submit` | The content and every attachment are hashed into a manifest |
| Review | `POST /reports/{id}/review` | Another reader in a firm |
| Sign | `POST /reports/{id}/sign` | Second factor, exact manifest, current credential, unchanged files |
| Deliver | `POST /reports/{id}/deliver` | The client can read it from here on |
| Check | `POST /reports/verify` | Anyone with the reference and digest |
| Correct or withdraw | `POST /reports/{id}/corrections`, `POST /reports/{id}/withdraw` | Signed bytes never change; parties who rely on it are told |

## What a signature means

The service signs the manifest with its own Ed25519 key on behalf of an identified
signer. That proves who signed, when and exactly what. It is not a qualified
electronic signature under any law: every answer says
`"legal_equivalence": "NOT_CLAIMED"`.

## Boundaries

- A title search repeats what an official source said, with its reference. An
  incomplete search is reported as incomplete, never as clear.
- A permit is recorded from the authority's decision. This service issues none.
- A certificate or report never changes a title, a payment or a listing. The
  service that owns the record decides after it has read the report back.
- Computed values name their method version. Market data is entered with its
  source; none is invented.

The records of each discipline follow. The legal, title, survey, valuation,
inspection, cost and assessment vocabularies are each exercised value by value in
`TestPSVocabulary`.

