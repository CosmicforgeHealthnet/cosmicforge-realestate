let activeAccount: string | undefined;

export function bindAccount(accountId?: string) {
  activeAccount = accountId;
}

export class ApiProblem extends Error {
  constructor(readonly status: number, readonly code: string, readonly requestId?: string, readonly retryAfter?: number) {
    super(code);
  }

  get hint() {
    if (this.code === "GATEWAY_NOT_CONFIGURED") return "This preview needs a configured API gateway before you can sign in.";
    if (this.code === "RECOVERY_CHANGED") return "This recovery request changed or expired. Return to sign-in and open recovery again.";
    if (this.code === "EVIDENCE_NOT_READY") return "The files are still being checked. Wait before submitting again.";
    if (this.code === "RECOVERY_FILE_INVALID") return "Choose a PDF, JPEG or PNG file no larger than 15 MB.";
    if (this.code === "COMPANY_IDENTITY_ATTACHED") return "This account already has a company identity. Check your workspace list.";
    if (this.code === "OFFER_EXPIRED") return "Set a new expiry before sending the offer.";
    if (this.code === "OFFER_PRICE_STALE") return "The listing price changed. Edit the draft and review the new price before sending.";
    if (this.code === "DECLINE_REASON_NOT_CONFIGURED") return "This reason is unavailable under the current policy. Review your selection.";
    if (this.code === "ACCESS_CODE_INVALID") return "The visitor code is invalid or expired. Check it with the customer and try again.";
    if (this.code === "AWAITING_CUSTOMER") return "Wait for the customer to confirm the proposed time.";
    if (this.code === "SLOT_OVERLAP") return "This time overlaps an open slot. Refresh the schedule and choose another time.";
    if (this.code === "LISTING_NOT_LIVE") return "Check the listing status. Only published or paused listings can open viewing slots.";
    if (this.code === "STEP_UP_REQUIRED") return "Confirm your identity to continue.";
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
