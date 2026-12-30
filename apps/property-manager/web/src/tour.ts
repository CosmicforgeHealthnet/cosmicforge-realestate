import { useEffect, useState } from "react";
import { call } from "./api";

const sections: Record<string, string[]> = {
  welcome: ["workspace"],
  registration: ["registration"],
  dashboard: ["schedule"],
  verification: ["P262"],
  kyb: ["P262"],
  firm: ["firm"],
  team: ["team"],
  profile: ["profile"],
  services: ["P155", "profile"],
  pricing: ["P171", "P155", "profile"],
  publication: ["profile"],
  appointment: ["P014", "P013"],
  agreement: ["P003", "P002"],
  mandate: ["authority", "P167"],
  portfolio: ["authority", "P167"],
  work: ["P076", "P074"],
  inspection: ["inspection", "P076", "P074"],
  maintenance: ["maintenance", "P167"],
  report: ["report"],
  earnings: ["P068", "Earnings"],
  payout: ["payout", "Payouts"],
  inbox: ["P060", "P058"],
  handover: ["P109", "P108"],
};
const find = (step: string) => {
  for (const target of sections[step] || []) {
    for (const el of document.querySelectorAll<HTMLElement>(
      '[data-guide="' + target + '"]',
    )) {
      if (el.getClientRects().length) return el;
    }
  }
};
export function focusLesson(step: string) {
  const el = find(step);
  if (!el) return false;
  if (el.tabIndex < 0 && !el.hasAttribute("tabindex"))
    el.setAttribute("tabindex", "-1");
  el.focus({ preventScroll: true });
  el.scrollIntoView({
    block: "center",
    behavior: matchMedia("(prefers-reduced-motion: reduce)").matches
      ? "instant"
      : "smooth",
  });
  return true;
}
export function useSpotlight(step: string) {
  const [available, setAvailable] = useState("");
  useEffect(() => {
    if (!step) return;
    let target: HTMLElement | undefined,
      previous: string | null = null;
    function clean() {
      if (!target) return;
      target.classList.remove("lesson-target");
      if (previous === null) target.removeAttribute("aria-describedby");
      else target.setAttribute("aria-describedby", previous);
    }
    function bind() {
      const el = find(step);
      if (el === target) return;
      clean();
      target = el;
      setAvailable(el ? step : "");
      if (!target) return;
      previous = target.getAttribute("aria-describedby");
      target.classList.add("lesson-target");
      target.setAttribute(
        "aria-describedby",
        [previous, "guide-instruction"].filter(Boolean).join(" "),
      );
    }
    const changes = new MutationObserver(bind);
    changes.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ["open", "hidden"],
    });
    bind();
    return () => {
      setAvailable("");
      changes.disconnect();
      clean();
    };
  }, [step]);
  return !!step && available === step;
}
export async function verifyVisit(
  firm: string,
  actor: string,
  inspection: boolean,
) {
  for (let offset = 0; ; offset += 100) {
    const page = await call("P074", {
      query: {
        firm_id: firm || undefined,
        assigned: "me",
        state: inspection ? "COMPLETED" : undefined,
        limit: 100,
        offset,
      },
    });
    if (
      page.items.some(
        (t) =>
          (t.firm_id || "") === firm &&
          t.assignee_id === actor &&
          (inspection
            ? t.kind === "INSPECTION" && !!t.completed_at
            : !!t.started_at),
      )
    )
      return true;
    if (!page.has_more || !page.items.length) return false;
  }
}
export async function verifyPortfolio(
  firm: string,
  fresh: boolean,
  staff: boolean,
) {
  for (let offset = 0; ; offset += 100) {
    const page = await call("P167", {
      query: {
        firm_id: firm || undefined,
        limit: 100,
        offset,
        freshness: fresh ? "FRESH" : undefined,
      },
    });
    if (
      page.items.some(
        (x) =>
          ((staff && !firm) || (x.firm_id || "") === firm) &&
          (!fresh || x.freshness === "FRESH"),
      )
    )
      return true;
    if (!page.has_more || !page.items.length) return false;
  }
}
export async function verifyReport(firm: string, actor: string) {
  for (let offset = 0; ; offset += 100) {
    const page = await call("P239", {
      query: { firm_id: firm || undefined, limit: 100, offset },
    });
    if (page.items.some((r) => r.author_id === actor && !!r.submitted_at))
      return true;
    if (!page.has_more || !page.items.length) return false;
  }
}
export async function verifyReturn(firm: string) {
  for (const h of (await call("P108")).items) {
    if (
      h.completed_at &&
      ((await call("P003", { path: { agreement_id: h.agreement_id } }))
        .firm_id || "") === firm
    )
      return true;
  }
  return false;
}
