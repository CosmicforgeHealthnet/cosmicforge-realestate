"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "./ui";

const professionals={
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
const managers={
  "appointment": {
    "name": "Request a manager appointment",
    "steps": [
      [
        "pm-find",
        "Find a manager",
        "Open the manager directory. Search by location and service."
      ],
      [
        "pm-profile",
        "Compare managers",
        "Open a profile to inspect regions, experience and services."
      ],
      [
        "pm-prices",
        "Compare published packages",
        "Read the included services, exclusions and prices."
      ],
      [
        "pm-package",
        "Choose a package",
        "Select the package and region that match your property."
      ],
      [
        "pm-property",
        "Select your property",
        "Check the property reference before continuing."
      ],
      [
        "pm-lock",
        "Request a quote",
        "Choose the billing date, term, units and optional extras. Lock the price for review."
      ],
      [
        "pm-request",
        "Review the request",
        "Check the amounts, expiry and cancellation terms. Only request an appointment if you agree. Signing the agreement is a separate decision."
      ]
    ]
  },
  "report": {
    "name": "Review a manager report",
    "steps": [
      [
        "pm-sites",
        "Choose property",
        "Open the list of properties you manage."
      ],
      [
        "pm-site",
        "Check the property",
        "Select the property whose reports you need."
      ],
      [
        "pm-reports",
        "Find submitted reports",
        "Open Manager reports. A manager must submit the report before it appears."
      ],
      [
        "pm-read",
        "Choose the reporting period",
        "Open the report and compare its dates with your mandate."
      ],
      [
        "pm-summary",
        "Review the findings",
        "Check the evidence, freshness and comments. Respond only if you wish to acknowledge, comment or escalate."
      ]
    ]
  }
} as const;
const paths={...professionals,...managers};
type Guide=keyof typeof paths;
type State={done?:Guide[];guide:Guide;stage:number;mode:"live"|"paused"|"complete"|"skipped"};
function load(key:string,choices:object):State|undefined{
 try{
  const v=JSON.parse(localStorage.getItem(key)??"null") as State|null;
  if(v&&(!v.done||(Array.isArray(v.done)&&v.done.every(g=>Object.hasOwn(paths,g))))&&Object.hasOwn(choices,v.guide)&&Number.isInteger(v.stage)&&v.stage>=0&&v.stage<paths[v.guide].steps.length&&["live","paused","complete","skipped"].includes(v.mode))return v;
 }catch{/* Local progress is optional. */}
}

export function ProfessionalGuide({scope,page,staff,launch,manager=false}:{scope:string;page:string;staff:boolean;launch:()=>void;manager?:boolean}){
 const choices=manager?managers:professionals;
 const kind=manager?"Manager":"Professional";
 const requested=manager?"ownesto:manager-requested":"ownesto:professional-requested";
 const key="ownesto:"+kind.toLowerCase()+"-guide:1:"+scope;
 const [state,set]=useState<State|undefined>(()=>load(key,choices));
 const [missing,absent]=useState(false);
 const [expanded,expand]=useState(false);
 const [preview,browse]=useState<number>();
 const target=useRef<HTMLElement|null>(null);
 const pageOpen=page===(manager?"managers":"professionals");
 const live=state?.mode==="live"&&pageOpen;
 function save(v:State){
   if(v.mode==="complete")v={...v,done:Array.from(new Set([...(v.done??[]),v.guide]))};
   set(v);expand(false);browse(undefined);
   try{localStorage.setItem(key,JSON.stringify(v));}catch{/* Keep the current walkthrough in memory. */}
 }
 useEffect(()=>{
   if(!live||!state)return;
   const path=paths[state.guide];
   const scan=()=>{
     const nodes=path.steps.map(([name])=>Array.from(document.querySelectorAll<HTMLElement>('[data-'+kind.toLowerCase()+'-step="'+name+'"]')).find(el=>el.getClientRects().length>0));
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
       set(next);browse(undefined);
       try{localStorage.setItem(key,JSON.stringify(next));}catch{/* Session progress still works. */}
     }
   };
   const received=(event:Event)=>{
     if(state.guide!==(manager?"appointment":"request")||(event as CustomEvent).detail!==(manager?scope.split(":").at(-1):scope))return;
     const next:State={...state,mode:"complete",done:Array.from(new Set([...(state.done??[]),state.guide]))};
     set(next);
     try{localStorage.setItem(key,JSON.stringify(next));}catch{/* Session progress still works. */}
   };
   const observer=new MutationObserver(scan);
   observer.observe(document.querySelector("main")??document.body,{childList:true,subtree:true});
   const frame=requestAnimationFrame(scan);
   window.addEventListener(requested,received);
   return ()=>{
    observer.disconnect();cancelAnimationFrame(frame);target.current?.removeAttribute("data-coached");target.current=null;
    window.removeEventListener(requested,received);
   };
 },[live,state,scope,key,manager,requested,kind]);
 if(!pageOpen&&page!=="help")return null;
 const open=(guide:Guide,stage=0)=>{
  save({guide,stage,mode:"live",done:state?.done});
  if(!pageOpen)launch();
 };
 if(live&&state){
  const path=paths[state.guide];
  const position=preview??state.stage;
  const [,title,text]=path.steps[position];
  return <aside className="panel guide professional-help stack" aria-label={kind+" walkthrough"}>
    <div className="split"><strong aria-live="polite">{preview!==undefined&&"Preview · "}{position+1} of {path.steps.length} · {title}</strong>
      <Button variant="ghost" onClick={()=>save({...state,mode:"paused"})}>Pause guide</Button></div>
    <p>{text}</p>
    {staff&&<p>Only proceed within your company permissions. Ask an authorised representative if you need additional access.</p>}
    {missing&&<p role="status">No matching control here. Check your access and records, or return to the directory. {manager?"Available steps depend on published packages and submitted reports.":"Requests without an issued quote have no terms to review."}</p>}
    <div className="cluster">
     <Button variant="ghost" disabled={position===0} onClick={()=>browse(position-1===state.stage?undefined:position-1)}>Back a step</Button>
     <Button variant="ghost" disabled={position===path.steps.length-1} onClick={()=>browse(position+1===state.stage?undefined:position+1)}>Next step</Button>
     {preview!==undefined?<Button variant="secondary" onClick={()=>browse(undefined)}>Return to current step</Button>:<>
     <Button variant="secondary" disabled={missing} onClick={()=>{target.current?.scrollIntoView({block:"center"});target.current?.focus({preventScroll:true});}}>Find step</Button>
     {!missing&&state.guide!=="request"&&state.guide!=="appointment"&&state.stage===path.steps.length-1&&<Button onClick={()=>save({...state,mode:"complete"})}>Finish review</Button>}</> }
     <Button variant="ghost" onClick={()=>save({...state,mode:"skipped"})}>Skip guide</Button>
    </div>
  </aside>;
 }
 const menu=page==="help"||expanded;
 return <section className={menu?"panel stack":"cluster"} aria-label={kind+" guides"}>
   {pageOpen&&<Button variant="ghost" aria-expanded={expanded} onClick={()=>expand(!expanded)}>{kind} guides</Button>}
   {state?.mode==="complete"&&pageOpen&&<span role="status">{paths[state.guide].name} · Guide complete</span>}
   {state&&(state.mode==="paused"||state.mode==="live")&&<Button variant="secondary" onClick={()=>open(state.guide,state.stage)}>Resume {kind.toLowerCase()} guide</Button>}
   {menu&&<>
    <h2>Work with {manager?"property managers":"professionals"}</h2>
    <p>Follow the highlighted controls. You decide which records to open and whether to send a request.</p>
    <div className="cluster">{(Object.keys(choices) as Guide[]).map(g=><Button key={g} variant="secondary" onClick={()=>open(g)}>
     {state?.done?.includes(g)?"Replay · ":""}{paths[g].name}
    </Button>)}</div>
   </>}
 </section>;
}
