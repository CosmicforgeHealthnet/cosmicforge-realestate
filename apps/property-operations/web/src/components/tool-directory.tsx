"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { HandCoins, PackageSearch, HardHat, BookOpenCheck, FileSignature, FileUser, CalendarCheck, MessageSquareText, Building2, ClipboardList, CalendarDays, FileChartColumn, KeyRound, BriefcaseBusiness,
  Wrench, Settings, Users, CircleHelp, LayoutGrid, Pin, X } from "lucide-react";
import { tools, type ToolKey } from "@/lib/tools";
import { Button } from "./ui";

const icons = { inventory:Building2, offers:ClipboardList, managers:Users, disputes:FileUser, rights:Users, transfers:FileSignature, sales:HandCoins, claims:FileUser, agreements:FileSignature, applications:FileUser, viewings:CalendarCheck, inquiries:MessageSquareText, portfolio: Building2, listings: ClipboardList, tenancies: KeyRound, stays: CalendarDays,
  maintenance: Wrench, reports: FileChartColumn, professionals: BriefcaseBusiness, settings: Settings,
  supply:PackageSearch, projects:HardHat, passports:BookOpenCheck, inbox: MessageSquareText, authority: FileSignature, team: Users, help: CircleHelp };
const key = (scope: string, field: string) => "ownesto:tools:v1:" + scope + ":" + field;
function read(scope: string, field: string): string[] {
  try {
    const value = JSON.parse(localStorage.getItem(key(scope,field)) ?? "[]");
    return Array.isArray(value) ? value.filter(v => typeof v === "string").slice(0,tools.length) : [];
  } catch { return []; }
}
function write(scope: string, field: string, values: string[]) {
  try {
    localStorage.setItem(key(scope,field),JSON.stringify(values));
    return true;
  } catch { return false; }
}

export function recordTool(scope: string, name: string) {
  if (tools.some(t => t.key === name)) {
    write(scope,"recent",[name,...read(scope,"recent").filter(v => v !== name)].slice(0,4));
  }
}

export function ToolDirectory({scope,personal,representative,select}:{
  scope:string; personal:boolean; representative:boolean; select:(name:ToolKey)=>void;
}) {
  const panel = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const [query,setQuery] = useState("");
  const [pins,setPins] = useState<string[]>([]);
  const [recent,setRecent] = useState<string[]>([]);
  const [warning,setWarning] = useState(false);
  const [open,setOpen] = useState(false);

  const show = useCallback(()=>{
    if (document.querySelector("dialog[open]")) return;
    setPins(read(scope,"pins"));
    setRecent(read(scope,"recent"));
    setWarning(false);
    setQuery("");
    setOpen(true);
  },[scope]);
  useEffect(()=>{
    if (open) {
      panel.current?.showModal();
      input.current?.focus();
    }
  },[open]);
  useEffect(()=>{
    function shortcut(e:KeyboardEvent) {
      if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase()==="k") {
        e.preventDefault();
        show();
        input.current?.focus();
      }
    }
    window.addEventListener("keydown",shortcut);
    return ()=>window.removeEventListener("keydown",shortcut);
  },[show]);

  const terms = query.toLowerCase().trim().split(/\s+/);
  const matches = tools.filter(tool =>
    (tool.scope === "workspace" || (tool.scope === "business" ? !personal : tool.scope === "principal" ? personal||representative : tool.scope === "personal" ? personal : representative)) &&
    terms.every(term => [tool.title,tool.detail,tool.keywords].join(" ").toLowerCase().includes(term)));
  const groups = [
    { label:"Pinned", items:matches.filter(t=>pins.includes(t.key)) },
    { label:"Recent", items:matches.filter(t=>!pins.includes(t.key) && recent.includes(t.key))
      .sort((a,b)=>recent.indexOf(a.key)-recent.indexOf(b.key)) },
    { label:"Tools", items:matches.filter(t=>!pins.includes(t.key) && !recent.includes(t.key)) },
  ];
  function choose(name:ToolKey) {
    panel.current?.close();
    select(name);
    requestAnimationFrame(()=>{
      const heading = document.querySelector<HTMLElement>("#main h1");
      if (heading) { heading.tabIndex = -1; heading.focus(); }
    });
  }
  return <>
    <Button variant="secondary" onClick={show} aria-haspopup="dialog" aria-keyshortcuts="Control+k Meta+k">
      <LayoutGrid size={18} aria-hidden /> <span className="account-label">All tools</span>
    </Button>
    <dialog ref={panel} className="tools-dialog" aria-labelledby="tools-title" onClose={()=>setOpen(false)}>
      {open && <>
        <header className="stack">
          <div className="split">
            <h2 id="tools-title">All tools</h2>
            <Button variant="ghost" aria-label="Close tools" onClick={()=>panel.current?.close()}><X size={20}/></Button>
          </div>
          <input ref={input} type="search" aria-label="Search tools" placeholder="Search tools and tasks"
            value={query} onChange={e=>setQuery(e.target.value)}
            onKeyDown={e=>{if(e.key==="Enter" && !e.nativeEvent.isComposing && matches.length===1)choose(matches[0].key);}}/>
          <p role="status" className="caption muted">{matches.length ? matches.length+" available in this workspace" : "No tools match. Try another word."}</p>
          {warning && <p role="alert">This browser couldn’t remember your pinned tools.</p>}
        </header>
        {groups.map(group=>group.items.length>0 && <section key={group.label} aria-label={group.label}>
          <h3 className="caption muted">{group.label}</h3>
          {group.items.map(t=>{
            const Icon = icons[t.key];
            const pinned = pins.includes(t.key);
            return <div key={t.key} className="tool-row">
              <button type="button" className="tool-link" onClick={()=>choose(t.key)}>
                <Icon size={20} aria-hidden/>
                <span><strong>{t.title}</strong><small className="muted">{t.detail}</small></span>
              </button>
              <Button variant="ghost" aria-pressed={pinned} aria-label={"Pin "+t.title} onClick={()=>{
                const next = pinned ? pins.filter(p=>p!==t.key) : [...pins,t.key];
                if(write(scope,"pins",next)){
                  setPins(next);
                  requestAnimationFrame(()=>panel.current?.querySelector<HTMLButtonElement>('[aria-label="Pin '+t.title+'"]')?.focus());
                } else setWarning(true);
              }}><Pin size={18} fill={pinned?"currentColor":"none"}/></Button>
            </div>;
          })}
        </section>)}
      </>}
    </dialog>
  </>;
}
