<!-- Written by scripts/closure/marketplace_documents.py. Do not edit by hand. -->

# Remaining gaps

## Internal gaps

Work that we could do ourselves and that is not done or not proved.

| ID | Requirement | What remains |
| --- | --- | --- |
| 02.20 | Trusted-device list, active-session list, remote logout and suspicious-login alerts. | TestSigningOutEndsOneDeviceOrAll: not run; TestANewDeviceIsAnnounced: not run; TestCustomerDailyLifeRealProcess: not run |
| 12.05 | Replacement roommate request, owner approval, addendum and responsibility transfer. | TestRoommateIsReplacedWithTheHoldersApproval: not run; TestMarketRoommateComesFromTheTenantsGroup: not run |
| 15.07 | Joint-venture expression of interest where the owner enables it. | TestMarketJointVentureNeedsACompanyThatAsks: not run |
| 26.05 | Shared-device privacy controls, automatic logout and sensitive-information masking. | sessions end by themselves and from any device, answers to private pages are never cached, and contacts and identity numbers are masked; what a shared screen shows is decided by the app; TestSigningOutEndsOneDeviceOrAll: not run; TestANewDeviceIsAnnounced: not run |

## Waiting for an account or key

The code exists and is tested against a labelled double.

| ID | Requirement | What remains |
| --- | --- | --- |
| 23.05 | SMS, email, in-app and consent-based WhatsApp notifications with secure links back to the platform. | the WhatsApp channel and the live email and SMS accounts are not activated |

## Waiting for a provider or partner

No provider or partner is chosen or offers it. The service says so to the customer and pretends nothing.

| ID | Requirement | What remains |
| --- | --- | --- |
| 02.02 | Authorised NIN, passport, driver’s-licence or other supported identity checks. | a registry provider for NIN, passport and licence checks is not chosen; checks are decided by a reviewer and say so |
| 02.18 | Selfie liveness and face-to-document matching. | a provider for liveness and face matching is not chosen |
| 11.05 | Rent calendar, reminders, receipts, arrears, approved late fees, auto-pay and statements. | automatic debit needs a mandate that the payment provider does not offer to us yet; reminders, one-tap payment pages, arrears, late fees and statements work |
| 13.06 | Utility payment and moving-service booking where available. | paying a utility supplier needs a biller connection that is not chosen; bills and receipts are recorded and movers are booked as a service |
| 20.02 | Bank transfer, card, supported mobile payment, virtual account, approved wallet and other local methods. | which methods are offered is decided by the CosmicForge Pay account; live keys are pending |
| 20.07 | Foreign-currency or diaspora payment where supported, with fee and conversion disclosure. | a conversion provider is not chosen; amounts are paid in the currency of the agreement and never converted silently |
| 23.06 | Voice and video call options where permitted, with masked contact details before the relevant parties agree to exchange direct information. | CF Meet has no published call contract; a call is agreed in the conversation and contacts stay masked until both sides share them |
| 29.02 | View approved partner options for monthly or instalment rent while the owner receives the agreed payment structure. | no finance partner has an agreement; products appear only for a recorded licence |
| 29.03 | Rent advance, rent guarantee, security-deposit support and moving-cost support where offered. | no finance partner has an agreement |
| 29.04 | Mortgage pre-qualification, lender comparison, repayment illustration, required deposit and eligibility checklist. | no lender has an agreement; the comparison and the illustration work with recorded terms |
| 29.08 | Financing application, offer, acceptance, repayment status, early settlement, missed payment support and dispute. | no finance partner has an agreement; the lifecycle runs against a labelled double |
| 30.02 | Tenant contents insurance, renter liability, rent-payment protection, security-deposit protection and emergency accommodation cover where offered. | no insurer has an agreement |
| 30.03 | Buyer title-risk, building, mortgage, transaction and property-condition protection where commercially and legally available. | no insurer has an agreement |
| 30.04 | Short-let and hotel travel, cancellation, guest damage and personal-property protection. | no insurer has an agreement |
| 30.06 | Consent-based purchase through verified insurance partners. | no insurer has an agreement; without its confirmation a policy is never shown as active |
| 31.02 | One-time access code, digital key, smart-lock invitation and access expiry where the property supports it. | no lock provider is connected; codes and keys that a person hands over are recorded, and a device never reports success by itself |
| 31.05 | Smart meter, utility reading and approved property-device information where available. | no meter provider is connected; readings are entered with a photograph |

## Waiting for a server

Only a server and the permission to use it are missing.

None.
