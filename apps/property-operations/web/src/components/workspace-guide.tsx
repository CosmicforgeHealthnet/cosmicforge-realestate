"use client";

import { useEffect, useState } from "react";
import { Button } from "./ui";

const version = "1";

export function WorkspaceGuide({ scope, personal, go, page }: {
  scope: string;
  personal: boolean;
  go: (section: "home" | "portfolio" | "help") => void;
  page: string;
}) {
  const key = `ownesto:guide:${version}:${scope}`;
  function read() {
    try { return localStorage.getItem(key) ?? "welcome"; }
    catch { return "welcome"; }
  }
  const [position, setPosition] = useState(read);
  const steps = [
    { title: "Switch workspaces", text: "Use Switch workspace to move between your personal records and company work.", anchor: "workspace-switch" },
    { title: "Open your portfolio", text: "Select Portfolio to see the records you can access in this workspace.", anchor: "portfolio" },
    ...(personal ? [{ title: "Start a property draft", text: "Use Add property to save a new property record. You decide when to submit the draft.", anchor: "add-property" },
      { title: "Complete the draft", text: "Enter the name, property type and address. Saving a draft does not publish your property.", anchor: "save-property" }] : []),
  ];
  const index = /^step[0-3]$/.test(position) ? Number(position.slice(-1)) : -1;
  const current = steps[index];

  const anchor = current?.anchor;
  const [unavailable, setUnavailable] = useState(false);
  useEffect(() => {
    if (!anchor || page === "help") return;
    let active: HTMLElement | null = null;
    const mark = () => {
      const target = document.querySelector<HTMLElement>(`[data-guide="${anchor}"]`);
      if (target !== active) {
        active?.removeAttribute("data-coached");
        active = target;
        if (target) {
          target.setAttribute("data-coached", "");
          if (anchor !== "save-property") target.scrollIntoView({ block: "nearest" });
        }
      }
      setUnavailable(!target);
    };
    const observer = new MutationObserver(mark);
    observer.observe(document.body, { childList: true, subtree: true });
    const frame = requestAnimationFrame(mark);
    const advance = (event: Event) => {
      const detail = (event as CustomEvent).detail;
      if (detail?.scope !== scope) return;
      const next = detail.action === "opened" ? "step3" : detail.action === "saved" ? "complete" : "step2";
      setPosition(next);
      try { localStorage.setItem(key, next); } catch { /* use memory */ }
    };
    window.addEventListener("ownesto:property-guide", advance);
    return () => {
      active?.removeAttribute("data-coached");
      observer.disconnect();
      cancelAnimationFrame(frame);
      window.removeEventListener("ownesto:property-guide", advance);
    };
  }, [scope, anchor, page, key]);

  function save(value: string) {
    setPosition(value);
    try { localStorage.setItem(key, value); } catch { /* session-only guidance */ }
  }

  function focus(anchor: string) {
    requestAnimationFrame(() => {
      const target = document.querySelector<HTMLElement>(`[data-guide="${anchor}"]`);
      if (target) {
        target.scrollIntoView({ block: "nearest", behavior: "instant" });
        target.focus({ preventScroll: true });
        target.animate([{ outlineOffset: "5px" }, { outlineOffset: "3px" }], {
          duration: document.documentElement.dataset.motion === "reduce" || window.matchMedia("(prefers-reduced-motion: reduce)").matches ? 1 : 180,
        });
      }
    });
  }

  function step(next: number) {
    if (next >= steps.length) { save("complete"); return; }
    save(`step${next}`);
    if (steps[next].anchor === "add-property") {
      go("portfolio");
    }
    focus(steps[next].anchor);
  }

  if (page === "help") return (
    <section className="panel stack">
      <h2>Workspace walkthrough</h2>
      <p className="muted">Find your workspace switcher and portfolio{personal ? ", then open your first property draft" : ""}.</p>
      <div className="cluster">
        {position.startsWith("pause") && <Button onClick={() => step(Number(position.slice(-1)))}>Resume walkthrough</Button>}
        <Button variant="secondary" onClick={() => { go("home"); step(0); }}>{position === "complete" ? "Replay walkthrough" : "Start walkthrough"}</Button>
      </div>
    </section>
  );

  if (position === "welcome" && page === "home") return <section className="panel stack">
    <h2>Welcome to Ownesto</h2>
    <p className="muted">{personal ? "This is your personal workspace for property records and portfolio activity." : "This company workspace shows the property and performance information available to your membership."}</p>
    <div className="cluster">
      <Button onClick={() => step(0)}>Show me around</Button>
      <Button variant="secondary" onClick={() => { go("portfolio"); step(personal ? 2 : 1); }}>Start my first task</Button>
      <Button variant="ghost" onClick={() => save("skipped")}>Maybe later</Button>
    </div>
  </section>;
  if (!current) return null;
  return <section className="panel stack guide" aria-label="Workspace walkthrough">
    <p className="caption muted">Step {index + 1} of {steps.length}</p>
    <h2>{current.title}</h2>
    <p>{current.text}</p>
    <div className="cluster">
      {unavailable ? <>
        <span role="status">This step needs the property register. Return to the register to start a new draft.</span>
        {page !== "portfolio" && <Button variant="secondary" onClick={() => step(2)}>Return to portfolio</Button>}
      </> : <Button variant="secondary" onClick={() => focus(current.anchor)}>Find control</Button>}
      {index > 0 && index < 3 && <Button variant="ghost" onClick={() => step(index - 1)}>Previous</Button>}
      {index < 2 && <Button onClick={() => step(index + 1)}>{index === steps.length - 1 ? "Done" : "Next"}</Button>}
      <Button variant="ghost" onClick={() => save(`pause${index}`)}>Pause</Button>
      <Button variant="ghost" onClick={() => save("skipped")}>Skip</Button>
    </div>
  </section>;
}
