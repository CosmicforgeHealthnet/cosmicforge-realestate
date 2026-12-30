"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "./ui";

const paths={
  request:{name:"Request a professional quote",steps:[
    ["service","Choose a service","Check the firm, location and service description before sharing a brief."],
    ["brief","Check availability","Choose Request a quote on a service accepting new work."],
    ["send","Describe the work","Choose a registered property, explain the work and review your details. Send only when ready. This does not authorise payment."],
  ]},
  review:{name:"Review a professional quote",steps:[
    ["requests","Open your requests","Choose My quote requests to find your previous briefs."],
    ["request-item","Choose a request","Use Review request to read its correspondence, scope and conflict check."],
    ["terms","Read the terms","Check the revision, expiry, cancellation and reliance terms. You can ask the professional for clarification without accepting."],
  ]},
  mandates:{name:"Check a professional mandate",steps:[
    ["mandates","Open mandates","Look here for agreements created when a quote is accepted."],
    ["mandate-item","Choose an agreement","Open a mandate to check whether the professional accepted and who is on the team."],
    ["mandate-terms","Review the engagement","Compare the agreed fee with the separate expense limit. Read any proposed changes before deciding."],
  ]}
} as const;
type Guide=keyof typeof paths;
type State={done?:Guide[];guide:Guide;stage:number;mode:"live"|"paused"|"complete"|"skipped"};
function load(key:string):State|undefined{
 try{
  const v=JSON.parse(localStorage.getItem(key)??"null") as State|null;
  if(v&&(!v.done||(Array.isArray(v.done)&&v.done.every(g=>Object.hasOwn(paths,g))))&&Object.hasOwn(paths,v.guide)&&Number.isInteger(v.stage)&&v.stage>=0&&v.stage<paths[v.guide].steps.length&&["live","paused","complete","skipped"].includes(v.mode))return v;
 }catch{/* Local progress is optional. */}
}

export function ProfessionalGuide({scope,page,staff,launch}:{scope:string;page:string;staff:boolean;launch:()=>void}){
 const key="ownesto:professional-guide:1:"+scope;
 const [state,set]=useState<State|undefined>(()=>load(key));
 const [missing,absent]=useState(false);
 const [expanded,expand]=useState(false);
 const target=useRef<HTMLElement|null>(null);
 const pageOpen=page==="professionals";
 const live=state?.mode==="live"&&pageOpen;
 function save(v:State){
   if(v.mode==="complete")v={...v,done:Array.from(new Set([...(v.done??[]),v.guide]))};
   set(v);expand(false);
   try{localStorage.setItem(key,JSON.stringify(v));}catch{/* Keep the current walkthrough in memory. */}
 }
 useEffect(()=>{
   if(!live||!state)return;
   const path=paths[state.guide];
   const scan=()=>{
     const nodes=path.steps.map(([name])=>Array.from(document.querySelectorAll<HTMLElement>('[data-professional-step="'+name+'"]')).find(el=>el.getClientRects().length>0));
     const index=nodes.reduce((n,element,i)=>element?i:n,-1);
     const element=index<0?null:nodes[index]??null;
     absent(!element);
     if(target.current!==element){
       target.current?.removeAttribute("data-coached");
       target.current=element;
       if(element){
         element.setAttribute("data-coached","");
         element.scrollIntoView({block:"nearest"});
       }
     }
     if(index>=0&&index!==state.stage){
       const next={...state,stage:index};
       set(next);
       try{localStorage.setItem(key,JSON.stringify(next));}catch{/* Session progress still works. */}
     }
   };
   const received=(event:Event)=>{
     if(state.guide!=="request"||(event as CustomEvent).detail!==scope)return;
     const next:State={...state,mode:"complete",done:Array.from(new Set([...(state.done??[]),state.guide]))};
     set(next);
     try{localStorage.setItem(key,JSON.stringify(next));}catch{/* Session progress still works. */}
   };
   const observer=new MutationObserver(scan);
   observer.observe(document.querySelector("main")??document.body,{childList:true,subtree:true});
   const frame=requestAnimationFrame(scan);
   window.addEventListener("ownesto:professional-requested",received);
   return ()=>{
    observer.disconnect();cancelAnimationFrame(frame);target.current?.removeAttribute("data-coached");target.current=null;
    window.removeEventListener("ownesto:professional-requested",received);
   };
 },[live,state,scope,key]);
 if(!pageOpen&&page!=="help")return null;
 const open=(guide:Guide,stage=0)=>{
  save({guide,stage,mode:"live",done:state?.done});
  if(!pageOpen)launch();
 };
 if(live&&state){
  const path=paths[state.guide];
  const [,title,text]=path.steps[state.stage];
  return <aside className="panel guide professional-help stack" aria-label="Professional walkthrough">
    <div className="split"><strong aria-live="polite">{state.stage+1} of {path.steps.length} · {title}</strong>
      <Button variant="ghost" onClick={()=>save({...state,mode:"paused"})}>Pause guide</Button></div>
    <p>{text}</p>
    {staff&&<p>Only proceed within your company permissions. Ask an authorised representative if you need additional access.</p>}
    {missing&&<p role="status">No matching control here. Check your access and records, or return to the directory. Requests without an issued quote have no terms to review.</p>}
    <div className="cluster">
     <Button variant="secondary" disabled={missing} onClick={()=>{target.current?.scrollIntoView({block:"center"});target.current?.focus({preventScroll:true});}}>Find step</Button>
     {!missing&&state.guide!=="request"&&state.stage===path.steps.length-1&&<Button onClick={()=>save({...state,mode:"complete"})}>Finish review</Button>}
     <Button variant="ghost" onClick={()=>save({...state,mode:"skipped"})}>Skip guide</Button>
    </div>
  </aside>;
 }
 const menu=page==="help"||expanded;
 return <section className={menu?"panel stack":"cluster"} aria-label="Professional guides">
   {pageOpen&&<Button variant="ghost" aria-expanded={expanded} onClick={()=>expand(!expanded)}>Professional guides</Button>}
   {state?.mode==="complete"&&pageOpen&&<span role="status">{paths[state.guide].name} · Guide complete</span>}
   {state&&(state.mode==="paused"||state.mode==="live")&&<Button variant="secondary" onClick={()=>open(state.guide,state.stage)}>Resume professional guide</Button>}
   {menu&&<>
    <h2>Work with professionals</h2>
    <p>Follow the highlighted controls. You decide which records to open and whether to send a request.</p>
    <div className="cluster">{(Object.keys(paths) as Guide[]).map(g=><Button key={g} variant="secondary" onClick={()=>open(g)}>
     {state?.done?.includes(g)?"Replay · ":""}{paths[g].name}
    </Button>)}</div>
   </>}
 </section>;
}
