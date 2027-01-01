"use client";

import {useEffect,useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {ArrowLeft,Building2,MessageCircle,Paperclip,Phone,Star} from "lucide-react";
import {call} from "@/lib/browser-api";
import type {Workspace} from "@/lib/contracts";
import type {WorksRequest,Conversation,ConversationPage,CustomerReview,InboxProperties} from "@/lib/customer-data";
import {Button,Field,Problem} from "./ui";
import {AgreementFile} from "./agreements";
import type {DeskPage,GuestAsk} from "@/lib/stay-desk";
import {CustomerRecords} from "./customer-records";
import {words} from "./dashboard";

type Place=InboxProperties["items"][number];
type Scope={workspaceId:string;propertyId:string};
type Feed={items:Conversation[];write:boolean};
type Ratings={items:CustomerReview[];write:boolean};
type Thread=ConversationPage&{write:boolean};
const date=(v:string)=>new Date(v).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const label=(p:Place)=>p.name||"Property · "+p.source_property_id.slice(-8);
const length=(value:string)=>new TextEncoder().encode(value.trim()).length;

function useSend(){
 const [busy,working]=useState(false),[error,fail]=useState<unknown>();
 const token=useRef({key:"",id:""}),pending=useRef<AbortController|null>(null);
 useEffect(()=>()=>pending.current?.abort(),[]);
 async function send<T>(action:string,data:object,receive:(r:T)=>void){
   if(pending.current)return;
   const ctrl=new AbortController();
   const key=JSON.stringify([action,data]);
   if(key!==token.current.key)token.current={key,id:v7()};
   pending.current=ctrl;working(true);fail(undefined);
   try{
     const result=await call<T>(action,{...data,intent:token.current.id},ctrl.signal);
     if(!ctrl.signal.aborted){token.current={key:"",id:""};receive(result);}
   }catch(e){if(!ctrl.signal.aborted)fail(e);}
   finally{pending.current=null;if(!ctrl.signal.aborted)working(false);}
 }
 return {busy,error,send};
}

export function CustomerInbox({workspace:w}:{workspace:Workspace}){
 const workspaceId=w.id;
 const [guests,desk]=useState(false);
 const [records,manage]=useState(false);
 const [works,showWorks]=useState(false);
 const [cursors,move]=useState<string[]>([]),[place,select]=useState<Place>();
 const after=cursors.at(-1);
 const result=useQuery({queryKey:["inbox-places",workspaceId,after],enabled:!place&&!works,gcTime:0,
   queryFn:({signal})=>call<InboxProperties>("customer-properties",{workspaceId,after},signal)});
 if(works)return <Works workspace={w} back={()=>showWorks(false)}/>;
 if(place&&guests)return <StayDesk place={place} workspace={w} back={()=>{desk(false);select(undefined);}}/>;
 if(place&&records)return <CustomerRecords key={w.id+place.source_property_id} workspace={w} propertyId={place.source_property_id} title={label(place)} back={()=>{select(undefined);manage(false);}}/>;
 if(place)return <Mailbox key={place.source_property_id} place={place} workspaceId={workspaceId} back={()=>{select(undefined);}}/>;
 const p=result.data;
 return <section className="panel stack customer">
  <div className="split"><div><p className="caption muted">{w.name}</p><h2>Choose a property</h2></div>
    <Button variant="secondary" disabled={result.isFetching} onClick={()=>result.refetch()}>Refresh properties</Button></div>
  {w.role!=="STAFF"&&<div className="customer-row split"><p>Review proposed work in rented properties</p><Button variant="secondary" onClick={()=>showWorks(true)}>Tenant works requests</Button></div>}
  <p>Choose a property to review conversations, visits and customer records.</p>
  {result.isError?<Problem value={result.error}/>:!p?<p role="status">Finding properties…</p>:<>
   {!p.items.length&&<p>No property references are available here.</p>}
   {p.items.map(v=><div className="split customer-row" key={v.source_property_id}>
    <div><h3><Building2 size={17} aria-hidden/> {label(v)}</h3><p className="caption muted">{v.source_property_id}</p></div>
    <div className="cluster">
    {v.records&&w.kind==="BUSINESS"&&v.property_id&&<Button variant="secondary" aria-label={"Guest requests for "+label(v)} onClick={()=>{desk(true);select(v);}}>Guest requests</Button>}
    {v.records&&<Button variant="secondary" aria-label={"Customer records for "+label(v)} onClick={()=>{manage(true);select(v);}}>Customer records</Button>}
    {v.chat||v.reviews?<Button aria-label={"Open "+label(v)} onClick={()=>select(v)}>Open inbox</Button>:!v.records&&<span>Customer access required</span>}
    </div>
   </div>)}
   <div className="cluster">
    {!!cursors.length&&<Button variant="secondary" onClick={()=>move(cursors.slice(0,-1))}>Previous properties</Button>}
    {p.next_cursor&&<Button variant="secondary" onClick={()=>move([...cursors,p.next_cursor!])}>More properties</Button>}
   </div>
  </>}
 </section>;
}
function Mailbox({workspaceId,place,back}:{workspaceId:string;place:Place;back:()=>void}){
 const [reviews,tab]=useState(!place.chat),[thread,open]=useState<string>();
 const propertyId=place.source_property_id;
 const scope={workspaceId,propertyId};
 const feed=useQuery<Feed|Ratings>({queryKey:["inbox",workspaceId,propertyId,reviews],gcTime:0,enabled:!thread,
   queryFn:({signal})=>reviews?call<Ratings>("customer-reviews",scope,signal):call<Feed>("customer-conversations",scope,signal)});
 if(thread)return <Chat scope={scope} threadId={thread} title={label(place)} back={()=>{open(undefined);feed.refetch();}}/>;
 const data=feed.data;
 return <section className="stack customer">
  <div className="panel stack">
   <div className="split"><h2>{label(place)}</h2><Button variant="ghost" onClick={back}><ArrowLeft size={17}/>Change property</Button></div>
   <div className="cluster">
    {place.chat&&<Button variant={reviews?"secondary":"primary"} aria-pressed={!reviews} onClick={()=>tab(false)}><MessageCircle size={17}/>Conversations</Button>}
    {place.reviews&&<Button variant={!reviews?"secondary":"primary"} aria-pressed={reviews} onClick={()=>tab(true)}><Star size={17}/>Customer reviews</Button>}
    <Button variant="ghost" disabled={feed.isFetching} onClick={()=>feed.refetch()}>Refresh records</Button>
   </div>
   {feed.isError?<Problem value={feed.error}/>:!data?<p role="status">Loading records…</p>:<>
    {!data.items.length&&<p>{reviews?"No customer reviews for this property.":"No conversations for this property."}</p>}
    {data.items.length===200&&<p>Only the latest 200 records are available.</p>}
    {!reviews&&(data as Feed).items.map(t=><div key={t.id} className="customer-row split">
      <div><p className="caption muted">{words(t.kind)} · {date(t.updated_at)}</p><h3>{t.customer_name}</h3>
       <p>{t.title} · {t.open?"Open":"Closed"}</p></div>
      <div className="cluster">{t.unread>0&&<strong>{t.unread} unread</strong>}<Button variant="secondary" onClick={()=>open(t.id)}>Read conversation</Button></div>
    </div>)}
   </>}
  </div>
  {reviews&&data&&!feed.isError&&(data as Ratings).items.map(r=><Review key={r.id+":"+r.version} r={r} scope={scope} write={data.write} refresh={()=>feed.refetch()}/>)}
 </section>;
}

function Review({r,scope,write,refresh}:{r:CustomerReview;scope:Scope;write:boolean;refresh:()=>void}){
 const [action,choose]=useState(""),[reason,select]=useState("FACTUALLY_WRONG"),[text,type]=useState(""),[confirmed,confirm]=useState(false);
 const {send,error,busy}=useSend();
 const respond=action==="RESPOND";
 const options=["FACTUALLY_WRONG","NOT_THIS_PLACE","ABUSIVE","PRIVATE_DATA","FRAUDULENT"];
 return <article className="stack panel">
  <div className="split"><h2><Star size={18}/>{r.overall} / 5 · {words(r.kind)}</h2><p>{words(r.state)} · {date(r.created_at)}</p></div>
  <p>{r.body}</p>
  <div className="cluster">{(["accuracy","communication","cleanliness","maintenance","safety","value","service"] as const).map(k=>
    r[k]!=null&&<span key={k}>{words(k)} {r[k]}/5</span>)}</div>
  {r.benefit&&<p>Benefit disclosed · {r.benefit}</p>}
  {r.response&&<p><strong>Our response</strong> · {r.response}</p>}
  {r.challenge&&<p>{words(r.challenge)} · {r.challenge_note}</p>}
  {r.decision_reason&&<p>Decision · {r.decision_reason}</p>}
  {write&&(!action?<div className="cluster">
   {!r.response&&["PUBLISHED","CHALLENGED"].includes(r.state)&&<Button onClick={()=>choose("RESPOND")}>Reply publicly</Button>}
   {!r.challenge&&r.state==="PUBLISHED"&&<Button variant="secondary" onClick={()=>choose("CHALLENGE")}>Challenge review</Button>}
  </div>:<fieldset disabled={busy} className="stack">
   {respond?<p>This reply will be public. Omit phone numbers and emails. You can respond once.</p>:<>
    <p>A low rating alone is insufficient. The review stays visible during moderation.</p>
    <label className="field">Reason<select value={reason} onChange={e=>{select(e.target.value);confirm(false);}}>
     {options.map(o=><option key={o} value={o}>{words(o)}</option>)}</select></label></>}
   <label className="field">{respond?"Public response":"Explanation"}<textarea maxLength={2000} value={text} onChange={e=>{type(e.target.value);confirm(false);}}/></label>
   <label><input type="checkbox" checked={confirmed} onChange={e=>confirm(e.target.checked)}/> {respond?"Publish my response":"Send my challenge for moderation"}</label>
   <Problem value={error}/>
   <div className="cluster">
    <Button disabled={!confirmed||busy||length(text)<3||length(text)>2000}
      onClick={()=>send("customer-answer",{...scope,reviewId:r.id,reply:{version:r.version,text,action,reason:respond?"":reason}},refresh)}>{respond?"Post public reply":"Submit challenge"}</Button>
    <Button variant="ghost" onClick={()=>{choose("");type("");confirm(false);}}>Discard</Button>
   </div>
  </fieldset>)}
 </article>;
}

function Chat({scope,threadId,title,back}:{scope:Scope;threadId:string;title:string;back:()=>void}){
 const [before,move]=useState<string>(),[note,announce]=useState("");
 const [text,type]=useState(""),[files,attach]=useState<(string|undefined)[]>([]);
 const [contact,share]=useState(""),[consent,agree]=useState(false);
 const [mode,pick]=useState("VOICE"),[start,choose]=useState(""),[topic,describe]=useState("");
 const [answer,review]=useState<{call_id:string;version:number;decision:string}>();
 const {busy,send,error}=useSend();
 const request={...scope,threadId,before};
 const result=useQuery({queryKey:["thread",scope.workspaceId,scope.propertyId,threadId,before],gcTime:0,refetchOnWindowFocus:false,
  queryFn:({signal})=>call<Thread>("customer-thread",request,signal)});
 const p=result.data,t=p?.conversation;
 const incoming=p?.messages.find(m=>!m.mine);
 function change(update:{step:string}&Record<string,unknown>,notice:string){
   announce("");
   send<Thread>("customer-change",{...request,update},()=>{
    if(update.step==="messages"){type("");attach([]);}
    if(update.step==="contact"){share("");agree(false);}
    if(update.step==="calls"){choose("");describe("");}
    review(undefined);announce(notice);
    if(before)move(undefined);else result.refetch();
   });
 }
 const [now,tick]=useState(()=>Date.now());
 useEffect(()=>{const timer=setInterval(()=>tick(Date.now()),15000);return()=>clearInterval(timer);},[]);
 const future=Date.parse(start)>now;
 return <section className="stack customer">
  <div className="panel stack">
   <div className="split"><div><p className="caption muted">{title}</p><h2>{t?.customer_name??"Conversation"}</h2></div>
    <Button disabled={busy} variant="ghost" onClick={back}><ArrowLeft size={17}/>Back to conversations</Button></div>
   <Problem value={error}/>{note&&<p role="status">{note}</p>}
   {result.isError?<><Problem value={result.error}/><Button onClick={()=>result.refetch()}>Check again</Button></>:!p||!t?<p role="status">Loading conversation…</p>:<>
    <p>{t.title} · {words(t.kind)} · {t.open?"Open":"Closed"}</p><p className="caption muted">Record · {t.record_id}</p>
    <div className="cluster">
     <Button variant="secondary" disabled={busy||result.isFetching} onClick={()=>before?move(undefined):result.refetch()}>Latest messages</Button>
     {p.next_before&&<Button variant="secondary" disabled={busy} onClick={()=>move(p.next_before!)}>Older messages</Button>}
     {p.write&&t.unread>0&&incoming&&<Button variant="ghost" disabled={busy} onClick={()=>change({step:"read",message_id:incoming.id},"Read marker saved.")}>Mark read through this page</Button>}
    </div>
    {!p.messages.length&&<p>No messages on this page.</p>}
    {p.messages.slice().reverse().map(m=><div key={m.id} className={"bubble"+(m.mine?" sent":"")}>
      <p className="caption muted">{m.mine?"Our side":t.customer_name} · {date(m.created_at)}</p><p>{m.body}</p>
      {m.warnings.map(k=><strong key={k}>{k==="PAYMENT_OUTSIDE"?"Payment warning · Keep payments on platform.":k==="CONTACT_DETAILS"?"Check contact sharing before responding.":words(k)}</strong>)}
      {Array.from({length:m.files},(_,i)=><Attachment key={i} position={i} request={{...request,messageId:m.id}}/>)}
    </div>)}
    {p.write&&t.open&&<fieldset className="stack" disabled={busy}>
      <label className="field">Message<textarea maxLength={4000} value={text} onChange={e=>type(e.target.value)}/></label>
      <p className="caption muted">Keep payment and contact information out of messages. Only attach files this customer may keep.</p>
      {files.map((_,i)=><div key={i}><AgreementFile workspaceId={scope.workspaceId} kind="CONVERSATION" conversation={{propertyId:scope.propertyId,threadId}}
        label={"Attachment "+(i+1)} onFile={id=>attach(prev=>prev.map((v,j)=>j===i?id:v))}/></div>)}
      <div className="cluster">
       {files.length<5&&<Button variant="secondary" onClick={()=>attach([...files,undefined])}><Paperclip size={17}/>Attach PDF or image</Button>}
       {!!files.length&&<Button variant="ghost" onClick={()=>attach(files.slice(0,-1))}>Remove last file</Button>}
       <Button disabled={busy||!length(text)||length(text)>4000||files.some(f=>!f)} onClick={()=>change({step:"messages",text,files},"Message sent.")}>Send message</Button>
      </div>
    </fieldset>}
   </>}
  </div>
  {p&&t&&!result.isError&&<>
   <section className="panel stack">
    <h2>Contact sharing</h2>
    <p>{t.their_contact?"Shared contact · "+t.their_contact:t.i_shared_contact?"Waiting for the customer to share contact details.":t.they_shared_contact?"The customer agreed to exchange contact details.":"Details are visible only when both sides agree."}</p>
    {p.write&&(t.open||t.i_shared_contact)&&<fieldset disabled={busy} className="stack">
     {!t.i_shared_contact&&<Field label="Email or phone to share" maxLength={200} value={contact} onChange={e=>{share(e.target.value);agree(false);}}/>}
     <label><input type="checkbox" checked={consent} onChange={e=>agree(e.target.checked)}/> {t.i_shared_contact?"Stop future sharing. The customer may have saved previous details.":"Allow this customer to see my contact details when they share theirs."}</label>
     <Button disabled={!consent||busy||!t.i_shared_contact&&(length(contact)<5||length(contact)>200)} onClick={()=>change({step:"contact",contact:t.i_shared_contact?"":contact},t.i_shared_contact?"Contact withdrawn.":"Sharing preference saved.")}>{t.i_shared_contact?"Withdraw contact":"Share contact"}</Button>
    </fieldset>}
   </section>
   <section className="panel stack">
    <h2><Phone size={18}/> Call requests</h2>
    <p>Times use your local time zone. Agreeing to a time does not start a CF Meet call.</p>
    {p.calls.map(c=><div className="customer-row stack" key={c.id}>
      <p><strong>{c.topic}</strong> · {words(c.mode)} · {date(c.starts_at)} · {words(c.state)}</p>
      {t.open&&p.write&&<div className="cluster">
       {(c.state==="AGREED"||c.state==="ASKED"&&c.asked_by==="HOLDER"?["CANCEL"]:c.state==="ASKED"&&c.asked_by==="CUSTOMER"?
        (Date.parse(c.starts_at)>now?["AGREE","DECLINE"]:["DECLINE"]):[]).map(decision=>
        <Button key={decision} disabled={busy} variant="secondary" onClick={()=>review({decision,call_id:c.id,version:c.version})}>{words(decision)} call</Button>)}
       {answer?.call_id===c.id&&answer.version===c.version&&(answer.decision!=="AGREE"||Date.parse(c.starts_at)>now)&&<>
        <Button disabled={busy} onClick={()=>change({step:"answer",...answer},"Call updated.")}>Confirm · {words(answer.decision)}</Button>
        <Button variant="ghost" disabled={busy} onClick={()=>review(undefined)}>Go back</Button>
       </>}
      </div>}
    </div>)}
    {t.open&&p.write&&!p.calls.some(c=>c.state==="ASKED")&&<fieldset className="stack" disabled={busy}>
     <label className="field">Call type<select value={mode} onChange={e=>pick(e.target.value)}><option value="VOICE">Voice</option><option value="VIDEO">Video</option></select></label>
     <Field label="Local time within the next three months" type="datetime-local" value={start} onChange={e=>choose(e.target.value)}/>
     <Field label="Topic" maxLength={300} value={topic} onChange={e=>describe(e.target.value)}/>
     <Button disabled={!future||length(topic)<3||length(topic)>300||busy} onClick={()=>change({step:"calls",mode,topic,starts_at:new Date(start).toISOString()},"Call requested.")}>Request call</Button>
    </fieldset>}
   </section>
  </>}
 </section>;
}

function Attachment({position,request}:{position:number;request:Scope&({threadId:string;messageId:string;before?:string}|{requestId:string;tenancyId:string;version:number})}){
 const [link,set]=useState<{url:string;expires_at:string}>();
 const [error,fail]=useState<unknown>();
 const [loading,busy]=useState(false);
 const ctrl=useRef<AbortController|null>(null);
 useEffect(()=>()=>ctrl.current?.abort(),[]);
 useEffect(()=>{if(link){const id=setTimeout(()=>set(undefined),Math.max(0,Date.parse(link.expires_at)-Date.now()));return()=>clearTimeout(id);}},[link]);
 async function prepare(){
   ctrl.current=new AbortController();busy(true);fail(undefined);
   try{set(await call("requestId" in request?"tenant-works-file":"customer-download",{...request,position},ctrl.current.signal));}
   catch(e){if(!ctrl.current.signal.aborted)fail(e);}
   finally{busy(false);}
 }
 return <div><Problem value={error}/>{link?<a rel="noopener noreferrer" target="_blank" referrerPolicy="no-referrer" href={link.url}>Open temporary link · {position+1}</a>:
  <Button disabled={loading} variant="secondary" onClick={prepare}>Check attachment {position+1}</Button>}</div>;
}

function Works({workspace,back}:{workspace:Workspace;back:()=>void}){
 const workspaceId=workspace.id;
 const result=useQuery({queryKey:["tenant-works",workspaceId],gcTime:0,refetchOnWindowFocus:false,
   queryFn:({signal})=>call<{items:WorksRequest[]}>("tenant-works",{workspaceId},signal)});
 return <section className="customer stack">
   <div className="panel stack">
    <div className="split"><div><p className="caption muted">{workspace.name}</p><h2>Tenant works requests</h2></div>
     <Button variant="secondary" onClick={back}>Back to customer inbox</Button></div>
    <div className="split"><p>Review proposed work, attached evidence and existing permissions.</p>
     <Button variant="ghost" disabled={result.isFetching} onClick={()=>result.refetch()}>Refresh requests</Button></div>
    {result.isError?<Problem value={result.error}/>:!result.data?<p role="status">Checking requests…</p>:
     !result.data.items.length?<p>No tenant works requests in this workspace.</p>:result.data.items.length===200&&<p>Showing up to 200 requests, pending first.</p>}
   </div>
   {!result.isError&&result.data?.items.map(r=><WorksDecision key={r.id+":"+r.version} workspaceId={workspaceId} record={r} reload={()=>result.refetch()}/>)}
 </section>;
}
function WorksDecision({workspaceId,record:r,reload}:{workspaceId:string;record:WorksRequest;reload:()=>void}){
 const {busy,send,error}=useSend();
 const [decision,choose]=useState(""),[until,expiry]=useState(""),[conditions,change]=useState(""),[confirm,check]=useState(false);
 const [today]=useState(()=>new Date());
 const start=new Date(today);start.setUTCDate(start.getUTCDate()+1);
 const end=new Date(today);end.setUTCFullYear(end.getUTCFullYear()+5);
 const grant=decision==="GRANT";
 const lookup={workspaceId,requestId:r.id,version:r.version,propertyId:r.property_id,tenancyId:r.tenancy_id};
 const min=start.toISOString().slice(0,10),max=end.toISOString().slice(0,10);
 return <article className="panel stack">
  <div className="split"><h2>{r.title}</h2><strong>{words(r.state)} · {date(r.created_at)}</strong></div>
  <p>{r.works}</p>
  <div className="caption muted"><p>Property · {r.property_id}</p>{r.unit_id&&<p>Unit · {r.unit_id}</p>}<p>Tenancy · {r.tenancy_id}</p></div>
  {r.answered_at&&<p>Answered · {date(r.answered_at)}</p>}
  {r.until&&<p>Expiry · {r.until.slice(0,10)} at 00:00 UTC</p>}
  {r.conditions&&<p>{r.conditions}</p>}
  {Array.from({length:r.files},(_,i)=><Attachment key={i} position={i} request={lookup}/>)}
  {!decision?<div className="cluster">
   {(r.state==="REQUESTED"?["GRANT","REFUSE"]:r.state==="GRANTED"?["REVOKE"]:[]).map(verb=>
    <Button key={verb} variant={verb==="GRANT"?"primary":"secondary"} onClick={()=>choose(verb)}>{words(verb)} permission</Button>)}
  </div>:<fieldset disabled={busy} className="stack">
   {grant&&<>
    <p>Permission ends at 00:00 UTC on the selected date or when the tenancy ends, whichever comes first.</p>
    <Field type="date" label="Expiry date" min={min} max={max} value={until} onChange={e=>{expiry(e.target.value);check(false);}}/>
   </>}
   {decision==="REVOKE"&&<p role="alert">Revoking permission immediately stops contracts and payments that depend on it.</p>}
   <label className="field">{grant?"Conditions (optional)":"Reason for decision"}
    <textarea maxLength={2000} value={conditions} onChange={e=>{change(e.target.value);check(false);}}/></label>
   <label><input type="checkbox" checked={confirm} onChange={e=>check(e.target.checked)}/> Confirm · {words(decision)} permission for these works</label>
   <Problem value={error}/>
   <div className="cluster">
    <Button disabled={!confirm||busy||length(conditions)>2000||(grant?until<min||until>max:conditions.trim().length<3)}
      onClick={()=>send("tenant-works-answer",{...lookup,decision,until,conditions},reload)}>Record works decision</Button>
    <Button variant="ghost" onClick={()=>{choose("");expiry("");change("");check(false);}}>Discard decision</Button>
   </div>
  </fieldset>}
 </article>;
}

type DeskKey={workspaceId:string;propertyId:string;canonical:string;offset:number;all:boolean};
function StayDesk({place,workspace,back}:{place:Place;workspace:Workspace;back:()=>void}){
 const [all,view]=useState(false),[offset,go]=useState(0),[selected,choose]=useState<GuestAsk>(),[confirmed,receipt]=useState<GuestAsk>();
 const target={workspaceId:workspace.id,propertyId:place.source_property_id,canonical:place.property_id!,offset,all};
 const queue=useQuery({queryKey:["guest-queue",target],gcTime:0,enabled:!selected&&!confirmed,refetchOnWindowFocus:false,
   queryFn:({signal})=>call<DeskPage>("guest-queue",target,signal)});
 const show=(mode:boolean)=>{view(mode);go(0);choose(undefined);receipt(undefined);};
 const result=queue.isFetching||queue.isError?undefined:queue.data;
 if(selected)return <GuestAnswer key={selected.id} target={target} title={label(place)} item={selected}
    back={()=>choose(undefined)} saved={r=>{choose(undefined);receipt(r);}}/>;
 return <section className="panel stack">
  <div className="split"><div><p className="caption muted">{workspace.name}</p><h2>{label(place)} · Guest requests</h2></div>
    <Button variant="ghost" onClick={back}>Back to properties</Button></div>
  {confirmed?<div className="stack"><p role="status">Guest response recorded</p><GuestDetails r={confirmed}/>
    <div><Button onClick={()=>show(all)}>Return to queue</Button></div></div>:<>
   <div className="cluster record-tabs">
    <Button aria-pressed={!all} variant={all?"ghost":"primary"} onClick={()=>show(false)}>Waiting</Button>
    <Button aria-pressed={all} variant={all?"primary":"ghost"} onClick={()=>show(true)}>All requests</Button>
    <Button disabled={queue.isFetching} variant="secondary" onClick={()=>queue.refetch()}>Refresh requests</Button>
   </div>
   {queue.isFetching&&<p role="status">Checking current requests…</p>}
   <Problem value={queue.error}/>
   {result&&<>
    {!result.items.length&&<p>No guest requests on this page.</p>}
    <ul className="section-list">{result.items.map(r=><li className="stack" key={r.id}>
     <GuestDetails r={r}/>
     {result.write&&(r.state==="OPEN"||r.state==="ACKNOWLEDGED")&&<div>
      <Button onClick={()=>choose(r)}>Respond to {words(r.kind)}</Button></div>}
    </li>)}</ul>
    <div className="cluster">
     <Button variant="secondary" disabled={!offset} onClick={()=>go(offset-20)}>Previous requests</Button>
     <span>Page {offset/20+1}</span>
     <Button variant="secondary" disabled={result.items.length<20||offset>=100000} onClick={()=>go(offset+20)}>Next requests</Button>
    </div>
   </>}
  </>}
 </section>;
}
function GuestDetails({r}:{r:GuestAsk}){
 return <article className="stack">
  <div className="split"><h3 className="stock-name">{words(r.kind)}</h3><span>{words(r.state)}</span></div>
  {r.kind==="EMERGENCY"&&<p role="alert" className="alert">Follow the property’s emergency procedure immediately.</p>}
  <p>{r.statement}</p>
  {r.details&&<p>{[r.details.date_from&&"From "+r.details.date_from,r.details.date_to&&"To "+r.details.date_to,r.details.rooms&&"Rooms · "+r.details.rooms].filter(Boolean).join(" · ")}</p>}
  <p className="caption muted">{date(r.created_at)} · Reservation <code>{r.reservation_id}</code></p>
  {r.answer&&<p>Last answer · {r.answer}</p>}
  {r.outcome_reference&&<p>Outcome · {r.outcome_reference}</p>}
  {r.guest_request_id&&<p>House task · <code>{r.guest_request_id}</code></p>}
 </article>;
}
function GuestAnswer({target,title,item,back,saved}:{target:DeskKey;title:string;item:GuestAsk;back:()=>void;saved:(r:GuestAsk)=>void}){
 const [state,decide]=useState(""),[answer,edit]=useState(""),[outcome,reference]=useState(""),[review,confirm]=useState(false);
 const {send,busy,error}=useSend();
 const valid=!!state&&length(answer)<=2000&&(state==="ACKNOWLEDGED"||answer.trim().length>=3)&&length(outcome)<=300;
 return <section className="panel stack">
  <div className="split"><h2>{title} · Respond</h2><Button variant="ghost" disabled={busy} onClick={back}>Reload queue</Button></div>
  <GuestDetails r={item}/>
  <fieldset className="stack" disabled={busy} onChange={()=>confirm(false)}>
    <label className="field">Response<select value={state} onChange={e=>decide(e.target.value)}>
     <option value="">Choose a response</option>
     {item.state==="OPEN"&&<option value="ACKNOWLEDGED">Acknowledge</option>}
     <option value="DONE">Completed</option><option value="DECLINED">Decline</option></select></label>
    <label className="field">Message to guest<textarea value={answer} maxLength={2000} onChange={e=>edit(e.target.value)}/></label>
    <Field label="Outcome reference (optional)" value={outcome} maxLength={300} onChange={e=>reference(e.target.value)}/>
  </fieldset>
  <p>Update the booking separately before confirming changes. Accepting a room service request can create a task for staff.</p>
  {!valid&&state&&<p>Use at least three characters for a final answer. The message and reference limits are 2,000 and 300 bytes.</p>}
  <label className="check-label"><input type="checkbox" checked={review} disabled={busy||!valid} onChange={e=>confirm(e.target.checked)}/>I checked the reservation and guest response.</label>
  <Problem value={error}/>
  <div><Button disabled={!review||!valid||busy} onClick={()=>send<GuestAsk>("guest-answer",{...target,requestId:item.id,reservation:item.reservation_id,version:item.version,state,answer:answer.trim(),outcome:outcome.trim()},saved)}>{busy?"Sending…":"Send response"}</Button></div>
 </section>;
}
