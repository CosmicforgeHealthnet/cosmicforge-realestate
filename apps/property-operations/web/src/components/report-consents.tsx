"use client";
import {useEffect,useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Workspace} from "@/lib/contracts";
import type {ProposalPage,ReportProposal} from "@/lib/passport-data";
import {words} from "./dashboard";
import {Button,Problem} from "./ui";

export function ReportConsents({workspace,back}:{workspace:Workspace;back:()=>void}){
 const workspaceId=workspace.id;
 const [pages,move]=useState<string[]>([]),[busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const [pending,review]=useState<{item:ReportProposal;allow:boolean;intent:string}>();
 const cursor=pages.at(-1),active=useRef<AbortController|null>(null);
 useEffect(()=>()=>active.current?.abort(),[]);
 const q=useQuery({queryKey:["report-consents",workspaceId,cursor],gcTime:0,refetchOnWindowFocus:false,
   queryFn:({signal})=>call<ProposalPage>("report-consents",{workspaceId,cursor},signal)});
 async function submit(){
  if(!pending||active.current)return;
  const ctrl=new AbortController();active.current=ctrl;
  fail(undefined);work(true);
  try{
    const r=await call<ReportProposal>("report-consent",{workspaceId,...pending},ctrl.signal);
    if(ctrl.signal.aborted)return;
    review(undefined);tell(pending.allow?"Consent recorded. The property holder still needs to decide.":"Report · "+words(r.state));
    await q.refetch();
  }catch(e){if(!ctrl.signal.aborted)fail(e);}
  finally{active.current=null;if(!ctrl.signal.aborted)work(false);}
 }
 function choose(item:ReportProposal,allow:boolean){tell("");fail(undefined);review({item,allow,intent:v7()});}
 function page(next:string[]){move(next);tell("");fail(undefined);}
 return <section className="panel stack customer">
  <div className="split"><h2>Report consent</h2><Button variant="ghost" disabled={busy} onClick={back}>Back to professionals</Button></div>
  <p>{workspace.name} · Decide which reports you commissioned may be offered for a property passport. The property holder chooses whether to accept them.</p>
  {note&&<p role="status">{note}</p>}
  {pending?<form className="stack" onSubmit={event=>{event.preventDefault();void submit();}}>
    <h3>{pending.item.title}</h3>
    <p>Property · {pending.item.property_ref}</p>
    <p>{pending.allow?"Allow the holder to consider this report with up to "+words(pending.item.visibility)+" visibility?":pending.item.state==="ACCEPTED"?"Withdraw consent and remove this report from the passport?":"Refuse this offer? This closes the proposal."}</p>
    <label><input type="checkbox" required/> I have checked the report and its audience.</label>
    <Problem value={error}/>
    <div className="cluster"><Button type="submit" disabled={busy}>Confirm decision</Button>
     <Button variant="ghost" disabled={busy} onClick={()=>{review(undefined);fail(undefined);void q.refetch();}}>Cancel</Button></div>
  </form>:<>
   <Problem value={q.error}/>
   <div><Button variant="secondary" disabled={q.isFetching} onClick={()=>q.refetch()}>Refresh consent</Button></div>
   {q.isFetching?<p role="status">Checking reports…</p>:!q.error&&q.data&&<>
    {!q.data.items.length&&<p>No reports have been proposed.</p>}
    {q.data.items.map(r=><article key={r.id} className="customer-row stack">
     <h3>{r.title} · {words(r.state)}</h3>
     <p>Property · {r.property_ref}</p><p>{words(r.kind)} · {words(r.standing)} · {words(r.visibility)} visibility</p>
     <p>{r.public_summary}</p>{r.end_reason&&<p>{r.end_reason}</p>}
     {r.state==="PROPOSED"&&r.consented_at&&<p>Consent recorded · Awaiting holder decision</p>}
     {q.data?.write&&<div className="cluster">
      {r.state==="PROPOSED"&&<>
       {!r.consented_at&&<Button onClick={()=>choose(r,true)}>Allow proposal</Button>}
       <Button variant="secondary" onClick={()=>choose(r,false)}>Refuse proposal</Button>
      </>}
      {r.state==="ACCEPTED"&&<Button variant="secondary" onClick={()=>choose(r,false)}>Withdraw consent</Button>}
     </div>}
    </article>)}
    <div className="cluster">
     {cursor&&<Button variant="ghost" onClick={()=>page(pages.slice(0,-1))}>Previous reports</Button>}
     {q.data.next_cursor&&<Button variant="secondary" onClick={()=>page([...pages,q.data!.next_cursor!])}>More reports</Button>}
    </div>
   </>}
  </>}
 </section>;
}
