export const disputeTargets=["property","account","ownership_record","listing","manager_assignment","tenancy","rent_obligation","deposit_obligation","agreement","sale_transaction","shortlet_booking","damage_claim","maintenance_request","professional_appointment","payout_account"] as const;
export const disputeCategories=["UNAUTHORIZED_MANAGER","FORGED_DOCUMENT","FALSE_OWNERSHIP","DUPLICATE_PROPERTY","PAYMENT_DIVERSION","ABUSE","PRIVACY","SERVICE_QUALITY","BILLING","SAFETY","OTHER"] as const;
export const activeCases=["OPEN","UNDER_REVIEW","AWAITING_INFORMATION"] as const;
export const caseStates=[...activeCases,"RESOLVED","REJECTED","WITHDRAWN"] as const;
