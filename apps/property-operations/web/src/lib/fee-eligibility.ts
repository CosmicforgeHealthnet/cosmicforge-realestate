import type {ManagerInvoice} from "./manager-oversight";
export const disputeAllowed=(state:string)=>!["SETTLED","FAILED","REVERSED","REFUNDED","CANCELLED","DISPUTED"].includes(state);
export const canCollect=(v:ManagerInvoice)=>!!v.beneficiary&&v.payable&&v.obligation.amount_minor>0&&["DUE","FAILED","OVERDUE"].includes(v.obligation.state)&&
 !v.payments?.some(p=>["CHECKOUT_PENDING","COLLECTED","ALLOCATED"].includes(p.state));
