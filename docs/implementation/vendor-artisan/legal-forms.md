# Business registration and corrections

The workspace owner can declare a business form when saving the registered name, country, registry and number. The response includes the applicable document labels. An omitted form preserves the existing dossier path for earlier clients. On a declared form, omission in a later edit preserves that form. Verification remains responsible for deciding whether the evidence is sufficient. The intake checklist is a staging design and needs compliance review before any commercial activation.

All four declared forms require private registration, registered address, beneficial ownership, authorized representative and signatory records. Attach a separate Media ID for each label. Tax, licence and bank evidence may accompany these records. Payment independently checks the destination.

| Declared form | Additional document labels |
| --- | --- |
| COMPANY | No additional form label |
| SOLE_PROPRIETORSHIP | PROPRIETOR_IDENTITY |
| PARTNERSHIP | PARTNERSHIP_AGREEMENT |
| OTHER | CONSTITUTION_DOCUMENT and JURISDICTION_AUTHORITY |

Every declared form outside the NG and CAC combination also requires JURISDICTION_AUTHORITY. Document labels describe the submission. They grant no legal exemption or sales permission. Verification receives the form together with registered details. A linked verification case freezes the form. Renewals and representative replacements recheck the same classification.

## Correcting a conflicting registration

Use `POST /verification-cases/{id}/registration-correction` on an owner's verified but conflicting business case. The owner needs a recent step-up, the current workspace version, the exact verification ID, a different registration number and a new classified dossier. Keep the registry and jurisdiction fixed. The route excludes registered workspaces and workspaces with category cases.

The Admin review contains the applicant's workspace and verification IDs and a digest of the proposed change. It omits the incumbent workspace, proposed number and Media IDs. Repeat the same proposal with a fresh command key to read the current review. Reusing the original command key replays the original response.

Two distinct Admin reviewers can clear a fresh application. Clearance supersedes the conflicting case and starts a draft for Verification. The first registration, money, contracts and staff stay with their existing workspaces. A stale verification refresh cannot register the corrected number. An applied correction blocks a destructive downgrade of its receipt table.

`TestDeclaredBusinessForms` and `TestConflictingRegistrationCorrection` exercise these paths with PostgreSQL and signed service fixtures.

## Role and category documents

Onboarding options return `category_evidence_types` per selected role. The progress response lists the required and additional types for each category. Files go through the category upload flow, scoped to the legal workspace, role and requested category. Common legal evidence cannot substitute for them.

For an itemized case, supply one `evidence_types` value for each distinct `media_ids` entry in upload order. Vendor files start with PRODUCT_PROVENANCE and may include COMMERCIAL_PERMIT, FACILITY_DOCUMENT, EQUIPMENT_DOCUMENT, PRODUCT_CERTIFICATION and PRODUCT_SAFETY. An Artisan case includes TRADE_QUALIFICATION and WORK_EXPERIENCE, with TRADE_REFERENCE, PORTFOLIO, TRADE_LICENCE, CREW_CREDENTIAL and TRADE_INSURANCE available as supporting types. Order is independent of which label is required.

A combined dossier uses the existing unlabelled submission path. Both paths send evidence to Verification for the exact subject. Neither activates a grant by itself. Verification and independent eligibility review determine sufficiency. More specific publication, worker and insurance checks still apply. The label and media arrays on a case are fixed. Replacing an itemized case requires classified evidence on a new case and at least one new file.
