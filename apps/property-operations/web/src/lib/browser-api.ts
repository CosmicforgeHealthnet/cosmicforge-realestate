let activeAccount: string | undefined;

export function bindAccount(accountId?: string) {
  activeAccount = accountId;
}

export class ApiProblem extends Error {
  constructor(readonly status: number, readonly code: string, readonly requestId?: string, readonly retryAfter?: number) {
    super(code);
  }

  get hint() {
    if(this.code==="OFFER_PRICE")return "Check the amount and decimal places for the selected currency.";
    if(this.code==="OFFER_INCOMPLETE")return "Add the description, location, land area where applicable and distinct photo or plan references before submitting.";
    if(this.code==="PUBLICATION_PROOF_REQUIRED")return "Check company authority, the property passport and legal review before publishing.";
    if(this.code==="PROPERTY_NOT_AVAILABLE")return "Check the active tenancy, sale or development allocation for this place.";
    if(this.code==="MEDIA_NOT_USABLE"||this.code==="MEDIA_NOT_READY")return "Use company photos or plans and wait for media scanning to finish.";
    if(this.code==="UNIT_REQUIRED")return "Select a unit before submitting a rental offer.";
    if(this.code==="SIGNED_REPORT")return "Open the signed report in Professional records on this passport.";
    if(this.code==="REPLACEMENT_REQUIRED")return "Give the resident another working way in through the same end date before revoking this pass.";
    if(this.code==="ACCESS_NOT_ALLOWED")return "Choose an agreed viewing, active stay or tenancy that has not ended.";
    if(this.code==="ACCESS_CHANGED"||this.code==="ACCESS_NOT_VALID")return "Refresh the pass to check its current status and available actions.";
    if(this.code==="ALREADY_SHARED")return "This customer already has the document. Refresh Shared files to check access.";
    if(this.code==="RECORD_NOT_FOUND")return "Check the customer record type, reference and selected property.";
    if(this.code==="REQUEST_ALREADY_OPEN")return "A request of this type is in progress. Open Data requests to review it.";
    if(this.code==="NO_CONSENT_REQUIRED")return "There are no other principals whose consent is required for this property.";
    if(this.code==="OWNERSHIP_SHARES_EXCEED_TOTAL")return "Reduce the share to leave a remainder for the primary owner.";
    if(this.code==="CANNOT_INVITE_SELF")return "Enter another person's verified account email.";
    if(this.code==="TRANSFER_INVITATION_EXPIRED")return "This transfer invitation expired. Ask the sender to review the case.";
    if(this.code==="SALE_ALREADY_OPEN")return "There is already a sale for this property. Review it in the sales register.";
    if(this.code==="SALE_ENDED")return "This sale has ended. Reload the register for the final record.";
    if(this.code==="BLOCKING_DILIGENCE_OPEN")return "Resolve or waive the outstanding blocking checks before contracting.";
    if(this.code==="MILESTONES_INCOMPLETE")return "Review the closing checklist and provide evidence for outstanding milestones.";
    if(this.code==="TRANSACTION_TYPE_MISMATCH")return "Choose a published sale listing for the same property.";
    if(this.code==="SUPPLY_CHANGED")return "Refresh the order and check its terms, authority and latest supplier status before continuing.";
    if(this.code==="PROJECT_CHARGE_CHANGED")return "Check the latest approved schedule, payable and charge details before continuing.";
    if(this.code==="PROJECT_AUTHORITY_CHANGED")return "Check the latest property authority, grant version and budget approvals before trying again.";
    if(this.code==="PROJECT_NOT_FOUND")return "Check the project authority reference and active workspace.";
    if(this.code==="PROJECT_PHOTO_NOT_FOUND")return "No matching photo is available. Check the phase and photo number before acceptance.";
    if(this.code==="INVALID_PROJECT")return "Check the contractor, inspector, budget and expiry. Include both references for an optional design.";
    if(this.code==="STEP_UP_METHOD_UNAVAILABLE")return "This method is unavailable for this sign-in. Choose another security method.";
    if(this.code==="INVALID_VERIFICATION_CODE")return "Check the code or request a new one.";
    if(this.code==="SESSION_REVIEW_CHANGED")return "The session changed. Check the latest details and choose a different session if needed.";
    if(this.code==="DEVICE_CHANGED")return "The device changed or was removed. Check the latest registration before trying again.";
    if(this.code==="UPLOAD_CANCELLED")return "Upload interrupted. Resume to check which parts arrived.";
    if (this.code === "REPORT_CHANGED") return "Check the latest report revision, validity and receipt before continuing.";
    if (this.code === "GUEST_VERIFICATION_REQUIRED") return "The primary guest must complete verification before approval or check-in.";
    if (this.code === "TOO_EARLY") return "Check the property’s local date. This stay action is not available yet.";
    if (this.code === "CLAIM_WINDOW_CLOSED") return "Report damage after checkout and within the listing’s claim window.";
    if (this.code === "DATES_UNAVAILABLE" || this.code === "CALENDAR_CONFLICT") return "These dates conflict with existing inventory. Reload the calendar and choose available nights.";
    if (this.code === "MAINTENANCE_PAYER_CHANGED") return "Refresh the work request and check the tenant agreement, expiry and your recent security verification.";
    if (this.code === "REVIEW_PAYMENT_REQUIRED") return "Reload the work request. Platform payment needs a separate review.";
    if (this.code === "QUOTE_NOT_AVAILABLE") return "This quote expired or is no longer available. Review current quotes.";
    if (this.code === "OVER_BUDGET") return "This quote exceeds the budget. Review the amount and approval requirements.";
    if (this.code === "GATEWAY_NOT_CONFIGURED") return "This preview needs a configured API gateway before you can sign in.";
    if (this.code === "RECOVERY_CHANGED") return "This recovery request changed or expired. Return to sign-in and open recovery again.";
    if (this.code === "EVIDENCE_NOT_READY") return "The files are still being checked. Wait before submitting again.";
    if (this.code === "RECOVERY_FILE_INVALID") return "Choose a PDF, JPEG or PNG file no larger than 15 MB.";
    if (this.code === "COMPANY_IDENTITY_ATTACHED") return "This account already has a company identity. Check your workspace list.";
    if (this.code === "AGREEMENT_NOT_STARTED") return "Wait for the start date in the property’s time zone before recording possession.";
    if (this.code === "INITIAL_RENT_UNPAID") return "Check the initial rent in Payment history. Move-in requires confirmation from the payment service.";
    if (this.code === "DEPOSIT_NOT_FUNDED") return "Move-in requires confirmation that the deposit is funded. Check its current status before retrying.";
    if (this.code === "PAYMENTS_RECEIVED") return "Payment has been received. Use move-out to reconcile funds before ending the tenancy.";
    if (this.code === "OBLIGATION_PARTLY_PAID") return "This obligation already has a payment. Review the receipt and refund options.";
    if (this.code === "RENT_CHANGE_EXPLANATION_REQUIRED") return "Explain the rent change to the tenant in at least ten characters.";
    if (this.code === "TERM_NOT_WHOLE_CYCLES") return "Choose a term that contains a whole number of rent cycles.";
    if (this.code === "TERMINATION_REQUIRED") return "Serve a termination notice first or choose a date at the end of the term.";
    if (this.code === "KEYS_OUTSTANDING") return "Record each return in Access inventory before confirming all returns.";
    if (this.code === "MOVE_OUT_CHECKLIST_REQUIRED") return "Complete and submit the departure inspection first.";
    if (this.code === "DEPOSIT_SETTLEMENT_PENDING") return "Wait for the payment service to confirm settlement before completing move-out.";
    if (this.code === "TENANT_ACK_EVIDENCE_REQUIRED") return "Attach the signed tenant checklist before submitting.";
    if (this.code === "OFFER_EXPIRED") return "Set a new expiry before sending the offer.";
    if (this.code === "OFFER_PRICE_STALE") return "The listing price changed. Edit the draft and review the new price before sending.";
    if (this.code === "DECLINE_REASON_NOT_CONFIGURED") return "This reason is unavailable under the current policy. Review your selection.";
    if (this.code === "ACCESS_CODE_INVALID") return "The visitor code is invalid or expired. Check it with the customer and try again.";
    if (this.code === "AWAITING_CUSTOMER") return "Wait for the customer to confirm the proposed time.";
    if (this.code === "SLOT_OVERLAP") return "This time overlaps an open slot. Refresh the schedule and choose another time.";
    if (this.code === "LISTING_NOT_LIVE") return "Check the listing status. Only published or paused listings can open viewing slots.";
    if (this.code === "STEP_UP_REQUIRED") return "Confirm your identity to continue.";
    if (this.code === "OUTCOME_NOT_RECORDED") return "The booking does not show that change. Update it first, then reload the request.";
    if (this.code === "MEMBERSHIP_CHANGED") return "Your workspace access changed. Refresh workspaces and check your current role.";
    if (this.code === "SESSION_CHANGED") return "Your account changed in another tab. Reload Ownesto to continue.";
    if (this.code === "INVITATION_UNAVAILABLE") return "This invitation is unavailable. Ask your company for a new one.";
    if (this.status === 401) return "This sign-in has expired. Request a new code or sign in again.";
    if (this.status === 403 || this.status === 404) return "This action or record isn’t available in your current account or workspace.";
    if (this.status === 409) return "This information changed. Refresh and check the current status before trying again.";
    if (this.status === 429) return "Too many attempts. Wait before requesting or entering another code.";
    if (this.status === 422) return "The code or details couldn’t be confirmed. Check your entry or request a new code.";
    if (this.status === 400) return "Check the details you entered and try again.";
    if (this.status === 0) return "Couldn’t connect. Check your connection and try again.";
    return "The service couldn’t confirm the request. Check the current status before trying again.";
  }
}

export async function call<T>(action: string, data: unknown = {}, signal?: AbortSignal): Promise<T> {
  let response: Response;
  try {
    response = await fetch("/api/ownesto/" + action, {
      method: "POST",
      cache: "no-store",
      headers: {
        "Content-Type": "application/json", "X-Ownesto-Request": "1",
        ...(activeAccount ? { "X-Ownesto-Account": activeAccount } : {}),
      },
      body: JSON.stringify(data),
      signal,
    });
  } catch (error) {
    if (signal?.aborted) throw error;
    throw new ApiProblem(0, "CONNECTION_UNAVAILABLE");
  }
  const envelope = await response.json().catch(() => null);
  if (!response.ok || !envelope || !Object.hasOwn(envelope, "data")) {
    if (activeAccount && response.status === 401 &&
        ["SIGN_IN_REQUIRED", "SESSION_CHANGED", "SESSION_REVOKED"].includes(envelope?.error?.code)) {
      window.dispatchEvent(new Event("ownesto:session-expired"));
    }
    const retry = response.headers.get("retry-after");
    throw new ApiProblem(response.status, envelope?.error?.code ?? "REQUEST_UNAVAILABLE",
      envelope?.error?.requestId, retry ? Number(retry) : undefined);
  }
  return envelope.data as T;
}
