"use client";

import { useEffect, useState } from "react";
import { QueryClient, QueryClientProvider, useQueryClient } from "@tanstack/react-query";
import { Enquiries } from "./enquiries";
import { Viewings } from "./viewings";
import { Applications } from "./rental-applications";
import {Rights} from "./rights";
import {Disputes} from "./disputes";
import {Managers} from "./managers";
import {Transfers} from "./transfers";
import {Sales} from "./sales";
import { Agreements } from "./agreements";
import { PanelLeftClose, PanelLeftOpen, Users, HandCoins, PackageSearch, HardHat, BookOpenCheck, FileSignature, FileUser, CalendarCheck, MessageSquareText, Settings, ArrowLeftRight, LogOut, LayoutDashboard, Building2, ClipboardList, CircleHelp, KeyRound, BriefcaseBusiness, Wrench, CalendarDays, FileChartColumn } from "lucide-react";
import { ApiProblem, bindAccount, call } from "@/lib/browser-api";
import type { Workspace } from "@/lib/contracts";
import { AccountEntry } from "./account-entry";
import { AccountSettings } from "./account-settings";
import { Portfolio, WorkspacePicker } from "./workspace";
import { OwnerPortfolio } from "./owner-portfolio";
import { Dashboard } from "./dashboard";
import { Reports } from "./reports";
import { PropertyOperations } from "./property-operations";
import {CompanyInventory} from "./company-inventory";
import {CompanyOffers} from "./company-offers";
import { Professionals } from "./professionals";
import { PropertyClaims } from "./property-claims";
import { Tenancies } from "./tenancies";
import { ToolDirectory, recordTool } from "./tool-directory";
import { Supply } from "./supply";
import { Projects } from "./projects";
import { Passports } from "./passports";
import { CustomerInbox } from "./customer-inbox";
import { MyAuthority } from "./my-authority";
import { Team } from "./team";
import {ProfessionalGuide} from "./professional-guide";
import { WorkspaceGuide } from "./workspace-guide";

const logoutMarker = "ownesto:logout-pending";
type Section = "inventory" | "offers" | "managers" | "disputes" | "rights" | "transfers" | "sales" | "supply" | "projects" | "passports" | "inbox" | "authority" | "claims" | "agreements" | "applications" | "viewings" | "inquiries" | "home" | "portfolio" | "listings" | "tenancies" | "professionals" | "maintenance" | "stays" | "reports" | "help" | "team";
import { Brand, Button, Problem } from "./ui";

type Account = { id: string; state: string };

export function Ownesto() {
  const [client] = useState(() => new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: 0, gcTime: 0 } },
  }));
  return <QueryClientProvider client={client}><Application /></QueryClientProvider>;
}

function Application() {
  const queryClient = useQueryClient();
  const [account, setAccount] = useState<Account>();
  const [compact,collapse]=useState(false);
  const [workspace, setWorkspace] = useState<Workspace>();
  const [settings, setSettings] = useState(false);
  const [section, setSection] = useState<Section>("home");
  const [filter, setFilter] = useState<string>();
  const [opening, setOpening] = useState(true);
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState<unknown>();
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    async function restore() {
      let pending = false;
      try { pending = localStorage.getItem(logoutMarker) === "1"; } catch {}
      if (pending) {
        await call("logout", {}, controller.signal);
        try { localStorage.removeItem(logoutMarker); } catch {}
        return;
      }
      return call<Account>("account", {}, controller.signal);
    }
    restore().then((value) => {
      if (!value) return;
      if (controller.signal.aborted) return;
      if (value.state !== "ACTIVE") throw new ApiProblem(403, "ACCOUNT_SUSPENDED");
      bindAccount(value.id);
      setAccount(value);
    }).catch((error: unknown) => {
      if (!controller.signal.aborted && (!(error instanceof ApiProblem) || error.status !== 401)) setProblem(error);
    }).finally(() => {
      if (!controller.signal.aborted) setOpening(false);
    });
    return () => controller.abort();
  }, [attempt]);

  useEffect(() => {
    function clear() {
      bindAccount();
      void queryClient.cancelQueries();
      queryClient.clear();
      setAccount(undefined);
      setWorkspace(undefined);
      setSettings(false);
      setOpening(false);
      setNotice("Your session changed. Sign in to continue.");
    }
    const channel = new BroadcastChannel("ownesto:session");
    channel.onmessage = clear;
    window.addEventListener("ownesto:session-expired", clear);
    return () => {
      channel.close();
      window.removeEventListener("ownesto:session-expired", clear);
    };
  }, [queryClient]);

  function notifyOtherTabs() {
    const channel = new BroadcastChannel("ownesto:session");
    channel.postMessage("changed");
    channel.close();
  }

  async function logout() {
    try { localStorage.setItem(logoutMarker, "1"); } catch {}
    const remote = call<{ confirmed: boolean }>("logout");
    bindAccount();
    void queryClient.cancelQueries();
    queryClient.clear();
    setAccount(undefined);
    setWorkspace(undefined);
    setSettings(false);
    setOpening(true);
    setNotice("");
    setProblem(undefined);
    notifyOtherTabs();
    try {
      const result = await remote;
      try { localStorage.removeItem(logoutMarker); } catch {}
      setNotice(result.confirmed ? "Signed out." : "Signed out on this tab. The gateway couldn’t confirm session revocation.");
    } catch { setNotice("Signed out on this tab. The gateway couldn’t confirm session revocation."); }
    finally { setOpening(false); }
  }

  function signedIn() {
    try { localStorage.removeItem(logoutMarker); } catch {}
    setNotice("");
    setProblem(undefined);
    setOpening(true);
    notifyOtherTabs();
    setAttempt((value) => value + 1);
  }

  function switchWorkspace() {
    void queryClient.cancelQueries();
    queryClient.clear();
    setWorkspace(undefined);
    setSettings(false);
  }

  function navigate(next: Section, filter?: string) {
    if(account && workspace) recordTool(account.id+":"+workspace.id,next);
    setSection(next);
    requestAnimationFrame(()=>{
      const active=document.querySelector<HTMLElement>(".workspace-nav [aria-current=page]");
      if(active&&matchMedia("(max-width:760px)").matches)active.scrollIntoView({block:"nearest",inline:"center"});
      window.scrollTo({top:0,behavior:"instant"});
    });
    setFilter(filter);
    setSettings(false);
  }

  const skip = <a className="skip-link button primary" href="#main">Skip to content</a>;
  if (!account) return (
    <div className="public-layout">
      {skip}
      <section className="public-side">
        <header className="split">
          <Brand />
          <Button variant="secondary" onClick={() => setSettings(!settings)}><Settings size={17} aria-hidden /> <span className="account-label">{settings ? "Back" : "Settings"}</span></Button>
        </header>
        <main className="public-content stack" id="main">
          <Problem value={problem} />
          {notice && <p role="status">{notice}</p>}
          {settings ? <><h1>Settings</h1><AccountSettings /></> :
            opening ? <p role="status">Checking your session…</p> : <AccountEntry onAuthenticated={signedIn} />}
        </main>
        <footer className="public-footer">Property Operations by CosmicForge</footer>
      </section>
      <aside className="hero">
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src="/brand/Templates/Architecture-concept.png" alt="" />
        <div className="hero-copy">
          <p className="hero-title">From land to keys.</p>
          <p>Follow your properties, projects and company work from one account.</p>
        </div>
      </aside>
    </div>
  );
  return (
    <div className="workspace-layout">
      {skip}
      <header className="workspace-bar split">
        <Brand />
        {workspace&&compact&&<strong className="rail-context">{workspace.name}</strong>}
        <nav className="cluster" aria-label="Account">
          {workspace && <ToolDirectory key={account.id+":"+workspace.id} scope={account.id+":"+workspace.id}
            personal={workspace.kind==="INDIVIDUAL"} representative={workspace.kind==="BUSINESS" && workspace.role==="REPRESENTATIVE"}
            select={key=>{
              if(key==="settings"){
                recordTool(account.id+":"+workspace.id,key);
                setSettings(true);
              } else navigate(key);
            }} />}
          {workspace && <Button data-guide="workspace-switch" variant="secondary" onClick={switchWorkspace}><ArrowLeftRight size={17} aria-hidden /> <span className="account-label">Switch workspace</span></Button>}
          <Button variant="ghost" onClick={() => setSettings(!settings)}><Settings size={17} aria-hidden /> <span className="account-label">{settings ? "Back" : "Settings"}</span></Button>
          <Button variant="ghost" onClick={logout}><LogOut size={17} aria-hidden /> <span className="account-label">Sign out</span></Button>
        </nav>
      </header>
      <div className={workspace ? "workspace-grid"+(compact?" compact":"") : ""}>
        {workspace && <nav className="workspace-nav" aria-label="Workspace">
          <Button className="rail-toggle" variant="ghost" aria-expanded={!compact} aria-label={compact?"Expand navigation":"Collapse navigation"} title={compact?"Expand navigation":"Collapse navigation"} onClick={()=>collapse(!compact)}>
            {compact?<PanelLeftOpen size={18}/>:<><PanelLeftClose size={18}/>Collapse navigation</>}
          </Button>
          <p className="caption muted">{workspace.kind === "INDIVIDUAL" ? "Personal workspace" : "Company workspace"}</p>
          <strong>{workspace.name}</strong>
          <Button aria-current={!settings && section === "home" ? "page" : undefined} variant="ghost" onClick={() => navigate("home")} title="Overview"><LayoutDashboard size={18} aria-hidden /><span>Overview</span></Button>
          <Button data-guide="portfolio" aria-current={!settings && section === "portfolio" ? "page" : undefined} variant="ghost" onClick={() => navigate("portfolio")} title="Portfolio"><Building2 size={18} aria-hidden /><span>Portfolio</span></Button>
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "listings" ? "page" : undefined} variant="ghost" onClick={() => navigate("listings")} title="Listings"><ClipboardList size={18} aria-hidden /><span>Listings</span></Button>}
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "inquiries" ? "page" : undefined} variant="ghost" onClick={() => navigate("inquiries")} title="Enquiries"><MessageSquareText size={18} aria-hidden /><span>Enquiries</span></Button>}
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "viewings" ? "page" : undefined} variant="ghost" onClick={() => navigate("viewings")} title="Viewings"><CalendarCheck size={18} aria-hidden /><span>Viewings</span></Button>}
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "applications" ? "page" : undefined} variant="ghost" onClick={() => navigate("applications")} title="Applications"><FileUser size={18} aria-hidden /><span>Applications</span></Button>}
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "agreements" ? "page" : undefined} variant="ghost" onClick={() => navigate("agreements")} title="Agreements"><FileSignature size={18} aria-hidden /><span>Agreements</span></Button>}
          {workspace.kind === "INDIVIDUAL" && workspace.role==="OWNER" && <Button aria-current={!settings && section === "sales" ? "page" : undefined} variant="ghost" onClick={() => navigate("sales")} title="Sales"><HandCoins size={18} aria-hidden /><span>Sales</span></Button>}
          {workspace.kind === "INDIVIDUAL" && workspace.role==="OWNER" && <Button aria-current={!settings && section === "transfers" ? "page" : undefined} variant="ghost" onClick={() => navigate("transfers")} title="Ownership transfers"><FileSignature size={18} aria-hidden /><span>Ownership transfers</span></Button>}
          {workspace.kind === "INDIVIDUAL" && workspace.role==="OWNER" && <Button aria-current={!settings && section === "managers" ? "page" : undefined} variant="ghost" onClick={() => navigate("managers")} title="Property managers"><Users size={18} aria-hidden /><span>Property managers</span></Button>}
          {workspace.kind === "INDIVIDUAL" && workspace.role==="OWNER" && <Button aria-current={!settings && section === "disputes" ? "page" : undefined} variant="ghost" onClick={() => navigate("disputes")} title="Disputes"><FileUser size={18} aria-hidden /><span>Disputes</span></Button>}
          {workspace.kind === "INDIVIDUAL" && workspace.role==="OWNER" && <Button aria-current={!settings && section === "rights" ? "page" : undefined} variant="ghost" onClick={() => navigate("rights")} title="Co-ownership and consent"><Users size={18} aria-hidden /><span>Co-ownership and consent</span></Button>}
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "tenancies" ? "page" : undefined} variant="ghost" onClick={() => navigate("tenancies")} title="Tenancies"><KeyRound size={18} aria-hidden /><span>Tenancies</span></Button>}
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "maintenance" ? "page" : undefined} variant="ghost" onClick={() => navigate("maintenance")} title="Maintenance"><Wrench size={18} aria-hidden /><span>Maintenance</span></Button>}
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "stays" ? "page" : undefined} variant="ghost" onClick={() => navigate("stays")} title="Short lets"><CalendarDays size={18} aria-hidden /><span>Short lets</span></Button>}
          {workspace.kind === "BUSINESS" && <Button aria-current={!settings && section === "authority" ? "page" : undefined} variant="ghost" onClick={()=>navigate("authority")} title="My authority"><FileSignature size={18} aria-hidden /><span>My authority</span></Button>}
          <Button aria-current={!settings && section === "supply" ? "page" : undefined} variant="ghost" onClick={()=>navigate("supply")} title="Orders and suppliers"><PackageSearch size={18} aria-hidden /><span>Orders and suppliers</span></Button>
          <Button aria-current={!settings && section === "projects" ? "page" : undefined} variant="ghost" onClick={()=>navigate("projects")} title="Construction projects"><HardHat size={18} aria-hidden /><span>Construction projects</span></Button>
          <Button aria-current={!settings && section === "passports" ? "page" : undefined} variant="ghost" onClick={()=>navigate("passports")} title="Property passports"><BookOpenCheck size={18} aria-hidden /><span>Property passports</span></Button>
          <Button aria-current={!settings && section === "inbox" ? "page" : undefined} variant="ghost" onClick={()=>navigate("inbox")} title="Customer inbox"><MessageSquareText size={18} aria-hidden /><span>Customer inbox</span></Button>
          <Button aria-current={!settings && section === "professionals" ? "page" : undefined} variant="ghost" onClick={() => navigate("professionals")} title="Professionals"><BriefcaseBusiness size={18} aria-hidden /><span>Professionals</span></Button>
          {workspace.kind === "INDIVIDUAL" && <Button aria-current={!settings && section === "reports" ? "page" : undefined} variant="ghost" onClick={() => navigate("reports")} title="Reports"><FileChartColumn size={18} aria-hidden /><span>Reports</span></Button>}
          <Button aria-current={!settings && section === "help" ? "page" : undefined} variant="ghost" onClick={() => navigate("help")} title="Help"><CircleHelp size={18} aria-hidden /><span>Help</span></Button>
        </nav>}
        <main className="workspace-content stack" id="main">
          <h1>{settings ? "Settings" : !workspace ? "Your workspaces" : {
            inventory:"Company inventory",offers:"Company offers",rights:"Co-ownership and consent",disputes:"Disputes",managers:"Property managers",transfers:"Ownership transfers",sales:"Sales",supply:"Orders and suppliers",projects:"Construction projects",passports:"Property passports",inbox:"Customer inbox",authority:"My authority", claims:"Property claims", inquiries:"Enquiries", viewings:"Viewings", applications:"Applications", agreements:"Agreements", team:"Team and access", home: "Overview", portfolio: "Portfolio", listings: "Listings", tenancies: "Tenancies", professionals: "Professionals", maintenance: "Maintenance", stays: "Short lets", reports: "Reports", help: "Help",
          }[section]}</h1>
          {workspace && !settings && <WorkspaceGuide
            key={"guide:" + account.id + ":" + workspace.id} scope={account.id + ":" + workspace.id}
            personal={workspace.kind === "INDIVIDUAL"} page={section} go={navigate}
          />}
          {workspace && !settings && <ProfessionalGuide key={"pro-guide:"+account.id+":"+workspace.id}
            scope={account.id+":"+workspace.id} page={section} staff={workspace.role==="STAFF"} launch={()=>navigate("professionals")}/>}
          {workspace?.kind==="INDIVIDUAL"&&workspace.role==="OWNER"&&!settings&&<ProfessionalGuide manager key={"manager-guide:"+account.id+":"+workspace.id}
            scope={account.id+":"+workspace.id} page={section} staff={false} launch={()=>navigate("managers")}/>}
          {settings ? <AccountSettings key={account.id} accountId={account.id} /> : !workspace ?
            <WorkspacePicker key={account.id} accountId={account.id} verify={() => setSettings(true)} select={(value) => { navigate("home"); setWorkspace(value); }} />
            : section === "home" ? <Dashboard workspace={workspace} accountId={account.id} open={navigate} />
            : section === "portfolio" && workspace.kind === "BUSINESS" ?
              <Portfolio key={`${account.id}:${workspace.id}`} workspace={workspace} accountId={account.id} />
            : section === "supply" ? <Supply key={workspace.id} workspace={workspace} />
            : section === "projects" ? <Projects key={workspace.id} workspace={workspace} />
            : section === "passports" ? <Passports key={workspace.id} workspace={workspace} />
            : section === "inbox" ? <CustomerInbox key={workspace.id} workspace={workspace} />
            : section === "inventory" ? workspace.kind==="BUSINESS" && <CompanyInventory key={workspace.id} workspace={workspace} />
            : section === "offers" ? workspace.kind==="BUSINESS" && <CompanyOffers key={workspace.id} workspace={workspace} />
            : section === "authority" ? workspace.kind==="BUSINESS" && <MyAuthority key={workspace.id} workspace={workspace} />
            : section === "team" ? workspace.kind==="BUSINESS" && workspace.role==="REPRESENTATIVE" &&
              <Team key={workspace.id} workspace={workspace} close={()=>navigate("home")} />
            : section === "inquiries" ? workspace.kind==="INDIVIDUAL" && <Enquiries key={account.id+workspace.id} workspaceId={workspace.id}/>
            : section === "viewings" ? workspace.kind==="INDIVIDUAL" && <Viewings key={account.id+workspace.id} workspaceId={workspace.id}/>
            : section === "applications" ? workspace.kind==="INDIVIDUAL" && <Applications key={account.id+workspace.id} workspaceId={workspace.id}/>
            : section==="sales" ? workspace.kind==="INDIVIDUAL" && workspace.role==="OWNER" && <Sales key={account.id+":"+workspace.id} workspaceId={workspace.id}/>
            : section==="transfers" ? workspace.kind==="INDIVIDUAL" && workspace.role==="OWNER" && <Transfers key={account.id+":"+workspace.id} workspaceId={workspace.id}/>
            : section==="managers" ? workspace.kind==="INDIVIDUAL" && workspace.role==="OWNER" && <Managers key={account.id+":"+workspace.id} workspaceId={workspace.id}/>
            : section==="disputes" ? workspace.kind==="INDIVIDUAL" && workspace.role==="OWNER" && <Disputes key={account.id+":"+workspace.id} workspaceId={workspace.id}/>
            : section==="rights" ? workspace.kind==="INDIVIDUAL" && workspace.role==="OWNER" && <Rights key={account.id+":"+workspace.id} workspaceId={workspace.id}/>
            : section === "agreements" ? workspace.kind==="INDIVIDUAL" && <Agreements key={account.id+workspace.id} workspaceId={workspace.id}/>
            : section==="claims" && (workspace.role==="OWNER"||workspace.role==="REPRESENTATIVE") ? <PropertyClaims key={account.id+":"+workspace.id} workspace={workspace} />
            : section === "tenancies" ? <Tenancies key={"tenancies:" + workspace.id} workspaceId={workspace.id} accountId={account.id} />
            : section === "professionals" ? <Professionals key={"professionals:" + workspace.id} workspace={workspace} accountId={account.id} />
            : (section === "maintenance" || section === "stays") ? <PropertyOperations key={section + workspace.id} workspaceId={workspace.id} accountId={account.id} maintenance={section === "maintenance"} />
            : section === "reports" ? <Reports key={"reports:" + workspace.id} workspaceId={workspace.id} accountId={account.id} />
            : section !== "help" && <OwnerPortfolio key={`${account.id}:${workspace.id}:${section}:${filter}`}
                workspace={workspace} accountId={account.id} initialStatus={filter} listings={section === "listings"} />}
        </main>
      </div>
    </div>
  );
}
