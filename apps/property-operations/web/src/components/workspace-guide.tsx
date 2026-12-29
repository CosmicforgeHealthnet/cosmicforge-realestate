"use client";

import { useState } from "react";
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
    ...(personal ? [{ title: "Start a property draft", text: "Use Add property to save a new property record. You decide when to submit the draft.", anchor: "add-property" }] : []),
  ];
  const index = /^step[0-2]$/.test(position) ? Number(position.slice(-1)) : -1;
  const current = steps[index];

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
    if (steps[next].anchor === "add-property") go("portfolio");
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
      <Button variant="secondary" onClick={() => { save("pause1"); go("portfolio"); }}>Start my first task</Button>
      <Button variant="ghost" onClick={() => save("skipped")}>Maybe later</Button>
    </div>
  </section>;
  if (!current) return null;
  return <section className="panel stack guide" aria-label="Workspace walkthrough">
    <p className="caption muted">Step {index + 1} of {steps.length}</p>
    <h2>{current.title}</h2>
    <p>{current.text}</p>
    <div className="cluster">
      <Button variant="secondary" onClick={() => focus(current.anchor)}>Find control</Button>
      {index > 0 && <Button variant="ghost" onClick={() => step(index - 1)}>Previous</Button>}
      <Button onClick={() => step(index + 1)}>{index === steps.length - 1 ? "Done" : "Next"}</Button>
      <Button variant="ghost" onClick={() => save(`pause${index}`)}>Pause</Button>
      <Button variant="ghost" onClick={() => save("skipped")}>Skip</Button>
    </div>
  </section>;
}
