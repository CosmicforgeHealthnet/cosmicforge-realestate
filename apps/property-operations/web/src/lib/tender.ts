import {z} from "zod";
import {id} from "./contracts";

const pos=z.int().positive(),digest=z.string().regex(/^[0-9a-f]{64}$/),instant=z.iso.datetime({offset:true});
const money=z.int().nonnegative().max(9000000000000000);
const bytes=(min:number,max:number)=>z.string().trim().refine(s=>{
 const n=new TextEncoder().encode(s).length;
 return n>=min&&n<=max;
},"Check the length of the description.");
const continuous=["KG","TONNE","M","M2","ML","L","M3"];
export const units=["PIECE","PAIR","BAG","ROLL","SHEET","SET","PACK","CARTON","PALLET",...continuous,"HOUR","DAY","WEEK","MONTH"];
const stock={quantity:z.string().regex(/^(0|[1-9]\d{0,17})(\.\d{1,6})?$/).refine(q=>/[1-9]/.test(q)),unit:z.enum(units)};
const valid=(s:{quantity:string;unit:string})=>!s.quantity.includes(".")||continuous.includes(s.unit);
const choices=z.array(bytes(1,100)).max(20);
const line=z.strictObject({...stock,type_id:id.refine(v=>v!=="00000000-0000-0000-0000-000000000000"),specification:bytes(5,500),
 due_at:instant,allowed_brands:choices,allowed_grades:choices});
const replacement=z.strictObject({asset_id:z.uuidv7(),version:pos});
const proposal=z.strictObject({region:bytes(2,32),budget_minor:money.positive(),deadline:instant,replacement:replacement.optional(),
 invite:z.array(z.uuidv7()).min(1).max(10).refine(a=>new Set(a.map(x=>x.toLowerCase())).size===a.length),
 budget_id:z.uuidv7().optional(),budget_line_no:pos.optional()});
export const tenderInput=proposal.extend({lines:z.array(line.refine(valid)).min(1).max(10)});
export function validWindow(input:z.infer<typeof tenderInput>,now:number){
 const deadline=Date.parse(input.deadline);
 return deadline>now&&deadline<=now+29*86400000&&input.lines.every(l=>Date.parse(l.due_at)>deadline&&Date.parse(l.due_at)<=now+30*86400000);
}
export const award=z.strictObject({request_id:id,line_id:id,request_version:pos,bid_id:id,bid_version:pos,offer_digest:digest});
const bid=z.object({...stock,rfq:award,seller_id:id,product_id:id,variant_id:id,product_version:pos,unit_minor:money.positive(),
 tax_per_unit_minor:money,shipping_per_unit_minor:money,brand:z.string(),grade:z.string(),lead_days:z.int().min(0).max(1825),
 warranty:z.string(),terms:z.string(),expires_at:instant,due_at:instant}).refine(valid);
const supplier=z.object({request_id:id,source_digest:digest,state:z.string(),version:pos,committed_minor:money,offers:z.array(bid).max(100).nullable().transform(a=>a??[])});
const stored=line.extend({id,allowed_brands:choices.nullable().transform(a=>a??[]),allowed_grades:choices.nullable().transform(a=>a??[])}).refine(valid);
const grant=proposal.extend({property_id:id,organisation_id:id.nullable(),owner_account_id:id.optional(),budget_id:id.nullable(),budget_line_no:z.int().nonnegative(),
 id,source_version:pos,digest,lines:z.array(stored).min(1).max(10)}).strip();
export const tender=z.object({grant,state:z.enum(["PROPOSED","APPROVED","PUBLISHED"]),version:pos,supplier:supplier.optional(),observed_at:instant.optional()}).refine(q=>{
 const g=q.grant,s=q.supplier;
 if(!s)return q.state!=="PUBLISHED";
 return q.state==="PUBLISHED"&&!!q.observed_at&&s.request_id===g.id&&s.source_digest===g.digest&&s.committed_minor<=g.budget_minor&&
  new Set(s.offers.map(b=>b.rfq.bid_id)).size===s.offers.length&&s.offers.every(b=>
  b.rfq.request_version===s.version&&b.rfq.request_id===g.id&&g.invite.includes(b.seller_id)&&g.lines.some(l=>l.id===b.rfq.line_id&&l.unit===b.unit&&l.due_at===b.due_at&&
  (!l.allowed_brands.length||l.allowed_brands.includes(b.brand))&&(!l.allowed_grades.length||l.allowed_grades.includes(b.grade))));
});
export type Tender=z.infer<typeof tender>;
export type Bid=z.infer<typeof bid>;

// Keep each operand exact, including decimal quantities and fees near the NGN ceiling.
const scaled=(q:string)=>{const [a,b=""]=q.split(".");return BigInt(a+b.padEnd(6,"0"));};
export function price(b:Bid){
 const qty=scaled(b.quantity),tax=qty*BigInt(b.tax_per_unit_minor);
 const total=tax+qty*(BigInt(b.unit_minor)+BigInt(b.shipping_per_unit_minor));
 if(tax%1000000n||total%1000000n||total>9000000000000000000000n)return;
 return {amount_minor:Number(total/1000000n),goods_tax_minor:Number(tax/1000000n)};
}
export function ready(q:Tender,b:Bid,now:number){
 const s=q.supplier,l=q.grant.lines.find(a=>a.id===b.rfq.line_id),cost=price(b);
 return !!(cost&&s&&l&&q.observed_at&&now-Date.parse(q.observed_at)<=600000&&["OPEN","PARTIALLY_AWARDED"].includes(s.state)&&
   now<Date.parse(q.grant.deadline)&&now<Date.parse(b.expires_at)&&now+b.lead_days*86400000<=Date.parse(b.due_at)&&
   scaled(b.quantity)<=scaled(l.quantity)&&cost.amount_minor<=q.grant.budget_minor-s.committed_minor);
}
