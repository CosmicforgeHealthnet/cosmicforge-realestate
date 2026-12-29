"use client";

import { useSyncExternalStore } from "react";

type Appearance = "system" | "light" | "dark";
const appearanceKey = "ownesto:appearance";
const motionKey = "ownesto:reduced-motion";
const timezoneKey = "ownesto:timezone";
const change = "ownesto:preferences-change";

function subscribe(update: () => void) {
  window.addEventListener(change, update);
  window.addEventListener("storage", update);
  return () => {
    window.removeEventListener(change, update);
    window.removeEventListener("storage", update);
  };
}

function getAppearance(): Appearance {
  const theme = document.documentElement.dataset.theme;
  return theme === "light" || theme === "dark" ? theme : "system";
}

export function DeviceSettings({ compact = false }: { compact?: boolean }) {
  const appearance = useSyncExternalStore(subscribe, getAppearance, () => "system" as Appearance);
  const reduce = useSyncExternalStore(subscribe, () => document.documentElement.dataset.motion === "reduce", () => false);
  const timezone = useSyncExternalStore(subscribe, () => {
    try { return localStorage.getItem(timezoneKey) === "Africa/Lagos" ? "Africa/Lagos" : "device"; }
    catch { return "device"; }
  }, () => "device");
  function save(key: string, value: string) {
    try {
      localStorage.setItem(key, value);
      const status = document.getElementById("preference-status");
      if (status) status.textContent = "";
    } catch {
      const status = document.getElementById("preference-status");
      if (status) status.textContent = "Your browser couldn’t remember this preference.";
    }
    window.dispatchEvent(new Event(change));
  }
  return (
    <section className="stack" aria-label="Device preferences">
      <div className="field">
        <label htmlFor="appearance">Appearance</label>
        <select id="appearance" value={appearance} onChange={(event) => {
          const value = event.currentTarget.value as Appearance;
          if (value === "system") delete document.documentElement.dataset.theme;
          else document.documentElement.dataset.theme = value;
          save(appearanceKey, value);
        }}>
          <option value="system">System</option><option value="light">Light</option><option value="dark">Dark</option>
        </select>
      </div>
      <label className="check-label">
        <input type="checkbox" checked={reduce} onChange={(event) => {
          const value = event.currentTarget.checked;
          if (value) document.documentElement.dataset.motion = "reduce";
          else delete document.documentElement.dataset.motion;
          save(motionKey, String(value));
        }} />
        Reduce motion
      </label>
      {!compact && <>
        <div className="field">
          <label htmlFor="timezone">Display time zone</label>
          <select id="timezone" value={timezone} onChange={(event) => save(timezoneKey, event.currentTarget.value)}>
            <option value="device">Device time zone</option><option value="Africa/Lagos">Africa/Lagos</option>
          </select>
        </div>
        <p className="caption muted">English (Nigeria) · Metric units · {new Intl.NumberFormat("en-NG", {
          style: "currency", currency: "NGN",
        }).format(120000)} · {new Intl.DateTimeFormat("en-NG", {
          dateStyle: "medium", timeZone: timezone === "device" ? "UTC" : timezone,
        }).format(new Date("2026-01-15T12:00:00Z"))}</p>
      </>}
      <p className="caption muted" id="preference-status" role="status" />
    </section>
  );
}
