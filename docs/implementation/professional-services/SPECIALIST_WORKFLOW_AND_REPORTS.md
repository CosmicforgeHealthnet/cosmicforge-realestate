<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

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


## Legal and conveyancing cases

Legal and conveyancing (V5 §6). A field with `*` is required.

**`POST /cases/{id}/conditions`** — Record a closing condition (`case.edit`)

- `kind*`: `CONDITION` or `CONSENT` or `STAMP_DUTY` or `REGISTRATION` or `PERFECTION` or `PAYMENT_EVIDENCE` or `DOCUMENT` or `OTHER`
- `mandatory`: boolean
- `reference`: string
- `responsible*`: string
- `stage*`: `OFFER` or `DUE_DILIGENCE` or `PRE_COMPLETION` or `COMPLETION` or `POST_COMPLETION`
- `title*`: string

**`POST /cases/{id}/notices`** — Record a served legal notice (`case.edit`)

- `kind*`: `COMPLETION` or `DEFAULT` or `TERMINATION` or `DEMAND` or `BREACH` or `OTHER`
- `method*`: `HAND` or `COURIER` or `REGISTERED_POST` or `EMAIL` or `AGENT`
- `recipient*`: string
- `reference`: string
- `response`: string
- `served_on*`: string

**`POST /cases/{id}/parties`** — Record a party and its authority (`case.edit`)

- `authority_basis*`: string
- `authority_verified`: boolean
- `capacity*`: `INDIVIDUAL` or `JOINT_OWNER` or `COMPANY` or `TRUSTEE` or `EXECUTOR` or `ATTORNEY` or `AGENT`
- `identity_checked`: boolean
- `name*`: string
- `role*`: `SELLER` or `BUYER` or `OWNER` or `LANDLORD` or `TENANT` or `DEVELOPER` or `OPERATOR` or `MANAGER` or `SIGNATORY` or `WITNESS` or `LENDER`

**`POST /cases/{id}/reviews`** — Record a document review (`case.edit`)

- `document*`: string
- `document_version*`: integer
- `notes*`: string
- `outcome*`: `ACCEPTABLE` or `CHANGES_NEEDED` or `REJECTED`
- `purpose*`: `PREPARED` or `REVIEWED` or `AMENDMENT`
- `source_note`: string
- `source_ref`: string

**`POST /mandates/{id}/cases/legal`** — Open a legal case (`case.edit`)

- `acts_for*`: `BUYER` or `SELLER` or `OWNER` or `LANDLORD` or `TENANT` or `DEVELOPER` or `OPERATOR` or `MANAGER` or `LENDER`
- `adjustment_note`: string
- `agreement_ref`: uuid
- `agreement_version`: integer
- `completion_on`: string
- `currency`: string
- `deposit_minor`: integer
- `jurisdiction*`: string
- `matter*`: `PURCHASE` or `SALE` or `TENANCY` or `COMMERCIAL_LEASE` or `LAND_LEASE` or `MANAGEMENT_MANDATE` or `DEVELOPMENT` or `HOSPITALITY` or `AMENDMENT` or `OPINION` or `DISPUTE` or `OTHER`
- `price_minor`: integer
- `questions`: list of string

## Title searches

Title search and encumbrance review (V5 §7). A field with `*` is required.

**`POST /cases/{id}/chain`** — Record one link of the title chain (`case.edit`)

- `dated_on*`: string
- `from*`: string
- `instrument*`: `ROOT_ALLOCATION` or `CERTIFICATE_OF_OCCUPANCY` or `DEED` or `GOVERNOR_CONSENT` or `GAZETTE` or `EXCISION` or `PROBATE` or `COURT_ORDER` or `CUSTOMARY_GRANT` or `LEASE` or `OTHER`
- `reference`: string
- `registered`: boolean
- `to*`: string
- `verified`: boolean

**`POST /cases/{id}/consistency`** — Record an identity or description check (`case.edit`)

- `consistent*`: boolean
- `detail*`: string
- `subject*`: `SELLER_IDENTITY` or `OWNER_IDENTITY` or `PROPERTY_DESCRIPTION` or `SURVEY_PLAN` or `AREA` or `SIGNATURE`

**`POST /cases/{id}/interests`** — Record a recorded interest or claim (`case.edit`)

- `amount_minor`: integer
- `currency`: string
- `detail*`: string
- `holder*`: string
- `kind*`: `MORTGAGE` or `CHARGE` or `LIEN` or `CAVEAT` or `LITIGATION` or `ACQUISITION` or `REVOCATION` or `RESTRICTION` or `LEASE` or `COMPETING_CLAIM`
- `reference`: string
- `severity*`: `LOW` or `MEDIUM` or `HIGH` or `CRITICAL`

**`POST /cases/{id}/searches`** — Record a registry search (`case.edit`)

- `authority*`: string
- `limitations`: string
- `official_reference`: string
- `parcel_ref*`: string
- `provenance*`: `OFFICIAL_DOCUMENT` or `OFFICIAL_VERBAL` or `THIRD_PARTY`
- `result*`: `NOTHING_ADVERSE` or `ADVERSE` or `DISPUTED` or `INCOMPLETE` or `UNAVAILABLE`
- `searched_on*`: string
- `subject*`: `TITLE` or `CHARTING` or `COURT` or `ACQUISITION` or `PROBATE` or `COMPANY_CHARGES` or `TAX` or `CAVEAT`

**`POST /mandates/{id}/cases/title`** — Open a title case (`case.edit`)

- `current_owner*`: string
- `parcel_ref*`: string
- `registry*`: string
- `search_valid_days*`: integer

## Land surveys

Survey, parcel and boundary (V5 §8). A field with `*` is required.

**`POST /cases/{id}/features`** — Record an easement, encroachment or access problem (`case.edit`)

- `correction`: string
- `detail*`: string
- `kind*`: `EASEMENT` or `RIGHT_OF_WAY` or `ENCROACHMENT` or `OVERLAP` or `ACCESS` or `DISPUTED_BEACON` or `ACQUISITION`
- `neighbour`: string
- `points`: list of {beacon: string, x*: string, y*: string}
- `severity*`: `LOW` or `MEDIUM` or `HIGH` or `CRITICAL`

**`POST /cases/{id}/geometry`** — Record a measured boundary (`case.edit`)

- `accuracy_mm*`: integer
- `instrument*`: `RTK_GNSS` or `TOTAL_STATION` or `STATIC_GNSS` or `DEED_PLOT` or `HANDHELD_GPS`
- `measured_on*`: string
- `parcel_ref*`: string
- `points*`: list of {beacon: string, x*: string, y*: string}
- `source*`: `FIELD` or `PLAN` or `REGISTRY`

**`POST /mandates/{id}/cases/survey`** — Open a survey case (`case.edit`)

- `area_unit*`: `SQM` or `HECTARE` or `ACRE` or `SQFT`
- `block`: string
- `confidential`: boolean
- `crs*`: string
- `document_area`: string
- `parcel_ref*`: string
- `plan_number`: string
- `scheme`: string
- `tolerance_bps`: integer

## Valuations

Valuation services (V5 §9). A field with `*` is required.

**`POST /cases/{id}/comparables`** — Record a comparable (`case.edit`)

- `adjustments`: list of {bps: integer, reason*: string}
- `area_sqm*`: string
- `currency*`: string
- `deal_on*`: string
- `description*`: string
- `kind*`: `SALE` or `LETTING` or `ASKING_PRICE` or `OFFER`
- `permission_to_use`: boolean
- `price_minor*`: integer
- `source*`: string
- `verified`: boolean
- `weight*`: integer

**`POST /cases/{id}/methods`** — Record a valuation method (`case.edit`)

- `cash_flows_minor`: list of integer
- `cost_per_sqm_minor`: integer
- `depreciation_bps`: integer
- `development_cost_minor`: integer
- `development_value_minor`: integer
- `discount_bps`: integer
- `gross_income_minor`: integer
- `inputs_have_evidence`: boolean
- `land_value_minor`: integer
- `method*`: `COMPARISON` or `INCOME` or `COST` or `RESIDUAL` or `DCF`
- `outgoings_minor`: integer
- `profit_bps`: integer
- `rationale*`: string
- `terminal_value_minor`: integer
- `void_bps`: integer
- `weight*`: integer
- `yield_bps`: integer

**`POST /mandates/{id}/cases/valuation`** — Open a valuation case (`case.edit`)

- `area_sqm*`: string
- `basis*`: `MARKET_VALUE` or `MARKET_RENT` or `REINSTATEMENT_COST` or `INVESTMENT_VALUE` or `FAIR_VALUE` or `GROSS_DEVELOPMENT_VALUE`
- `currency*`: string
- `disclosure*`: string
- `fee_depends_on_value`: boolean
- `independent*`: boolean
- `inspected`: boolean
- `interest*`: string
- `method_version*`: string
- `occupancy*`: `VACANT` or `OWNER_OCCUPIED` or `TENANTED` or `PART_TENANTED` or `UNKNOWN`
- `override_minor`: integer
- `override_reason`: string
- `property_type*`: string
- `purpose*`: `SALE` or `PURCHASE` or `RENT` or `LENDING` or `INSURANCE` or `TAX` or `ACCOUNTING` or `DEVELOPMENT` or `HOSPITALITY` or `DISPUTE`
- `round_to_minor*`: integer
- `valid_days*`: integer
- `valuation_date*`: string

## Inspections

Property and building inspection (V5 §10). A field with `*` is required.

**`POST /cases/{id}/checks`** — Record a checklist answer (`case.edit`)

- `code*`: string
- `note`: string
- `result*`: `PASS` or `FAIL` or `NOT_INSPECTED` or `NOT_APPLICABLE`
- `room`: string

**`POST /cases/{id}/readings`** — Record a meter reading (`case.edit`)

- `meter*`: string
- `read_on*`: string
- `serial`: string
- `unit*`: string
- `value*`: string

**`POST /mandates/{id}/cases/inspection`** — Open a inspection case (`case.edit`)

- `access_limits`: string
- `inspected_on`: string
- `type*`: `PRE_PURCHASE` or `PRE_RENTAL` or `MOVE_IN` or `MOVE_OUT` or `HANDOVER` or `MAINTENANCE` or `SAFETY` or `INSURANCE` or `REINSPECTION`
- `weather`: string

## Quantity surveying

Quantity surveying and cost services (V5 §11). A field with `*` is required.

**`POST /cases/{id}/actuals`** — Record a committed, certified, invoiced or paid amount with its source (`case.edit`)

- `amount_minor*`: integer
- `kind*`: `COMMITTED` or `CERTIFIED` or `INVOICED` or `PAID` or `REFUNDED` or `RETAINED`
- `line_id`: uuid
- `on_date*`: string
- `reference*`: string
- `source*`: `PAYMENT` or `VENDOR_ARTISAN` or `PROPERTY_OPERATIONS` or `CONTRACT` or `SITE_MEASUREMENT`

**`POST /cases/{id}/cost/submit`** — Ask the client to approve this exact bill as the baseline (`case.edit`)


**`POST /cases/{id}/lines`** — Record a bill of quantities line (`case.edit`)

- `description*`: string
- `drawing_id`: uuid
- `hire_periods`: integer
- `lead_days`: integer
- `quantity*`: string
- `rate_minor*`: integer
- `refundable_deposit_minor`: integer
- `section*`: string
- `tax_exempt`: boolean
- `type*`: `MATERIAL` or `LABOUR` or `TRADE` or `EQUIPMENT_HIRE` or `PRELIMINARY` or `PROVISIONAL` or `FEE`
- `unit*`: string
- `waste_bps`: integer

**`POST /cases/{id}/tenders`** — Record a tender for comparison (`case.edit`)

- `bidder*`: string
- `exclusions`: list of string
- `program_days*`: integer
- `rates*`: list of {line_id*: uuid, rate_minor*: integer}
- `reference`: string

**`POST /cases/{id}/variations`** — Record a variation; it counts after the client approves it (`case.edit`)

- `amount_minor`: integer
- `delay_days`: integer
- `drawing_id`: uuid
- `reason*`: string
- `title*`: string

**`POST /mandates/{id}/cases/cost`** — Open a cost case (`case.edit`)

- `assumptions`: string
- `ceiling_minor`: integer
- `contingency_bps`: integer
- `currency*`: string
- `rate_source*`: string
- `rates_on*`: string
- `stage*`: `ESTIMATE` or `TENDER` or `CONTRACT` or `FINAL_ACCOUNT` or `LIFECYCLE`
- `tax_bps`: integer

## Development monitoring

Development/off-plan and construction monitoring (V5 §12). A field with `*` is required.

**`POST /cases/{id}/observations`** — Record observed progress (`case.edit`)

- `complete_bps`: integer
- `note`: string
- `observed_on*`: string
- `quality*`: `ACCEPTABLE` or `REWORK` or `NOT_ASSESSED`
- `spent_minor`: integer
- `spent_source*`: string
- `stage_id*`: uuid

**`POST /cases/{id}/releases`** — Record a recommendation on a stage payment (`case.edit`)

- `reason*`: string
- `recommended_minor`: integer
- `requested_minor*`: integer
- `stage_id*`: uuid

**`POST /cases/{id}/stages`** — Record a stage of the approved program (`case.edit`)

- `budget_minor*`: integer
- `ends_on*`: string
- `name*`: string
- `starts_on*`: string

**`POST /mandates/{id}/cases/monitoring`** — Open a monitoring case (`case.edit`)

- `budget_minor*`: integer
- `currency*`: string
- `ends_on*`: string
- `stage_ref`: uuid
- `stage_version`: integer
- `starts_on*`: string

## Specialist assessments

Environmental, safety and specialist assessments (V5 §13). A field with `*` is required.

**`POST /cases/{id}/hazards`** — Record a hazard (`case.edit`)

- `advice*`: string
- `detail*`: string
- `immediate_danger`: boolean
- `location*`: string
- `priority*`: `ROUTINE` or `SOON` or `URGENT`
- `responsible*`: `OWNER` or `TENANT` or `LANDLORD` or `DEVELOPER` or `CONTRACTOR` or `MANAGER` or `UNKNOWN`
- `severity*`: `LOW` or `MEDIUM` or `HIGH` or `CRITICAL`
- `title*`: string

**`POST /cases/{id}/measurements`** — Record a measurement (`case.edit`)

- `calibrated_until`: string
- `instrument*`: string
- `location*`: string
- `parameter*`: string
- `taken_on*`: string
- `unit*`: string
- `value*`: string

**`POST /mandates/{id}/cases/assessment`** — Open a assessment case (`case.edit`)

- `data_licence`: string
- `data_source`: string
- `method*`: string
- `site_visited`: boolean
- `type*`: `FLOOD` or `DRAINAGE` or `ENVIRONMENTAL` or `CONTAMINATION` or `STRUCTURAL` or `FIRE` or `ACCESSIBILITY` or `ENERGY` or `PEST` or `GEOTECHNICAL` or `GENERAL_SAFETY`
- `valid_days*`: integer

## Architecture and engineering

Integrated architecture, design and engineering workspace. A field with `*` is required.

**`POST /cases/{id}/calculations`** — Record an engineering calculation (`case.edit`)

- `assumptions*`: list of string
- `capacity*`: string
- `demand*`: string
- `drawing_id*`: uuid
- `element*`: string
- `method*`: string
- `method_version*`: string
- `reference*`: string
- `software`: string
- `unit*`: string

**`POST /cases/{id}/drawings`** — Record a drawing or model revision (`case.edit`)

- `change_note`: string
- `discipline*`: `ARCHITECTURE` or `STRUCTURE` or `CIVIL` or `MECHANICAL` or `ELECTRICAL` or `PLUMBING` or `GEOTECHNICAL` or `INTERIOR` or `LANDSCAPE`
- `format*`: `PDF` or `IMAGE` or `DWG` or `DXF` or `IFC`
- `kind*`: `DRAWING` or `MODEL` or `SPECIFICATION` or `SCHEDULE`
- `number*`: string
- `release*`: `ISSUED_FOR_REVIEW` or `ISSUED_FOR_CONSTRUCTION` or `AS_BUILT`
- `revision*`: string
- `scale`: string
- `title*`: string

**`POST /cases/{id}/markups`** — Record a remark, question or clash on a drawing (`case.edit`)

- `drawing_id*`: uuid
- `for_discipline`: string
- `kind*`: `COMMENT` or `RFI` or `CLASH` or `SUBMITTAL`
- `severity*`: `LOW` or `MEDIUM` or `HIGH` or `CRITICAL`
- `sheet`: string
- `text*`: string
- `x`: string
- `y`: string

**`POST /cases/{id}/records/{entry_id}/approve`** — Approve a drawing or calculation of a colleague; an approved drawing replaces its earlier revision (`case.edit`)

- `notes*`: string
- `version*`: integer

**`POST /cases/{id}/records/{entry_id}/submit`** — Ask the client to approve one exact drawing revision (`case.edit`)


**`POST /mandates/{id}/cases/design`** — Open a design case (`case.edit`)

- `brief*`: string
- `budget_minor`: integer
- `constraints`: string
- `currency`: string
- `deliverables*`: list of string
- `spaces`: list of string
- `standards`: list of string

## Planning and permits

Town planning, permits and approvals. A field with `*` is required.

**`POST /cases/{id}/permit-conditions`** — Record a condition of a permit (`case.edit`)

- `before*`: `START` or `STAGE` or `OCCUPATION` or `NONE`
- `permit_id*`: uuid
- `text*`: string

**`POST /cases/{id}/permits`** — Record the authority's decision (`case.edit`)

- `drawing_id`: uuid
- `expires_on`: string
- `issued_on`: string
- `official_reference`: string
- `scope*`: string
- `status*`: `PENDING` or `GRANTED` or `REFUSED` or `WITHDRAWN` or `REVOKED` or `UNKNOWN`

**`POST /cases/{id}/submissions`** — Record a submission or query with its receipt (`case.edit`)

- `currency`: string
- `detail*`: string
- `drawing_id`: uuid
- `kind*`: `APPLICATION` or `QUERY` or `RESPONSE` or `FEE` or `INSPECTION` or `WITHDRAWAL`
- `official_fee_minor`: integer
- `official_reference`: string
- `on_date*`: string

**`POST /mandates/{id}/cases/planning`** — Open a planning case (`case.edit`)

- `applicant*`: string
- `application*`: `FEASIBILITY` or `DEVELOPMENT_PERMIT` or `BUILDING_PERMIT` or `CHANGE_OF_USE` or `DEMOLITION` or `RENEWAL` or `COMPLETION_CERTIFICATE` or `OTHER`
- `authority*`: string
- `jurisdiction*`: string
- `land_use*`: string
- `requirements`: string

## Construction projects

Full construction project intelligence. A field with `*` is required.

**`POST /cases/{id}/acceptances`** — Record independent acceptance of an activity (`case.edit`)

- `activity_code*`: string
- `note`: string
- `report_id*`: uuid

**`POST /cases/{id}/activities`** — Record an activity of the program (`case.edit`)

- `after`: list of {code*: string, lag_days: integer}
- `budget_minor`: integer
- `code*`: string
- `duration_days`: integer
- `level*`: `PHASE` or `TASK` or `MILESTONE`
- `name*`: string
- `resource`: string
- `units`: integer

**`POST /cases/{id}/change-orders`** — Record a change order; it takes effect when the client approves it (`case.edit`)

- `affects`: list of `DESIGN` or `BOQ` or `PERMIT` or `INSPECTION`
- `amount_minor`: integer
- `drawing_id`: uuid
- `drop`: list of string
- `reason*`: string
- `set`: list of {after: list of object, budget_minor: integer, code*: string, duration_days: integer, level*: `PHASE` or `TASK` or `MILESTONE`, name*: string, resource: string, units: integer}
- `title*`: string

**`POST /cases/{id}/diary`** — Record a site diary day (`case.edit`)

- `accuracy_m`: integer
- `crew`: list of {people*: integer, trade*: string, vendor_reference: string}
- `delays`: string
- `latitude`: string
- `longitude`: string
- `on_date*`: string
- `weather`: string
- `weather_source`: string
- `work*`: string

**`POST /cases/{id}/incidents`** — Record a safety incident or near miss (`case.edit`)

- `detail*`: string
- `happened_on*`: string
- `immediate_danger`: boolean
- `kind*`: `NEAR_MISS` or `INJURY` or `DAMAGE` or `ENVIRONMENTAL`
- `required_action*`: string
- `severity*`: `LOW` or `MEDIUM` or `HIGH` or `CRITICAL`
- `title*`: string

**`POST /cases/{id}/progress`** — Record measured progress of an activity (`case.edit`)

- `code*`: string
- `complete_bps`: integer
- `on_date*`: string
- `spent_minor`: integer
- `spent_source*`: string
- `started_on*`: string

**`POST /cases/{id}/project/baseline`** — Ask the client to approve this exact program (`case.edit`)


**`POST /cases/{id}/project/handover`** — Offer the finished project to the client (`case.edit`)


**`POST /cases/{id}/questions`** — Record a request for information or a submittal (`case.edit`)

- `drawing_id`: uuid
- `kind*`: `RFI` or `SUBMITTAL`
- `text*`: string
- `to*`: string

**`POST /cases/{id}/risks`** — Record a risk (`case.edit`)

- `cost_minor`: integer
- `delay_days`: integer
- `impact*`: integer
- `likelihood*`: integer
- `response*`: string
- `responsible*`: string
- `title*`: string

**`POST /cases/{id}/supplies`** — Record a material, crew or equipment need and its fulfilment (`case.edit`)

- `activity_code*`: string
- `committed_minor`: integer
- `item*`: string
- `lead_days`: integer
- `ordered`: string
- `planned*`: string
- `received`: string
- `required_by*`: string
- `unit*`: string
- `used`: string
- `vendor_contract_id`: uuid
- `vendor_line_id`: uuid
- `vendor_reference`: string

**`POST /cases/{id}/warranties`** — Record a warranty or defect-liability period (`case.edit`)

- `ends_on*`: string
- `item*`: string
- `provider*`: string
- `reference`: string
- `starts_on*`: string
- `terms`: string

**`POST /mandates/{id}/cases/project`** — Open a project case (`case.edit`)

- `budget_minor*`: integer
- `currency*`: string
- `ends_on*`: string
- `resources`: list of {name*: string, units*: integer}
- `source_version`: integer
- `starts_on*`: string
