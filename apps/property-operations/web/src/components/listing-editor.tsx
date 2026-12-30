"use client";

import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import {
  transactionType, pricePeriod, paymentCycle, type ListingDetail, type ListingPreview, type PricingSchedule,
} from "@/lib/listing-contracts";
import type { PersonalProperty } from "@/lib/portfolio-contracts";
import { ViewingSlots } from "./viewing-slots";
import {HostControls} from "./host-controls";
import { ListingMarket } from "./listing-market";
import { ListingPhotos } from "./listing-photos";
import { words } from "./dashboard";
import { Button, Field, Problem } from "./ui";

export function ListingEditor({ workspaceId, initialId, onBack, onChanged }: {
  workspaceId: string; initialId?: string; onBack: () => void; onChanged: () => void;
}) {
  const [listingId, setListingId] = useState(initialId);
  const [cursor, setCursor] = useState<string>();
  const [preview, setPreview] = useState<ListingPreview>();
  const [pending, setPending] = useState<"publish" | "pause" | "withdraw" | "archive">();
  const [photos, setPhotos] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const intent = useRef<{ key: string; identity: string } | undefined>(undefined);
  const propertyChoices = useQuery({
    queryKey: ["listing-property-choices", workspaceId, cursor],
    queryFn: ({ signal }) => call<{ items: PersonalProperty[]; next_cursor?: string }>("owner-properties", { workspaceId, cursor }, signal),
    enabled: !listingId,
  });
  const detail = useQuery({
    queryKey: ["listing-details", workspaceId, listingId],
    queryFn: ({ signal }) => call<ListingDetail>("owner-listing", { workspaceId, listingId }, signal),
    enabled: Boolean(listingId),
  });
  const schedule = useQuery({
    queryKey: ["listing-pricing", workspaceId, listingId],
    queryFn: ({ signal }) => call<PricingSchedule>("listing-pricing", { workspaceId, listingId }, signal),
    enabled: Boolean(listingId),
  });
  const listing = detail.data;
  // PublishListing moves a ready draft through READY_FOR_REVIEW in one transaction.
  const canRequestPublication = listing && listing.pause_source !== "ADMIN" &&
    (listing.allowed_next_statuses.includes("PUBLISHED") ||
     (listing.status === "DRAFT" && listing.allowed_next_statuses.includes("READY_FOR_REVIEW")));

  function key(action: string, value: unknown) {
    const identity = JSON.stringify([action, value]);
    if (intent.current?.identity !== identity) intent.current = { identity, key: crypto.randomUUID() };
    return intent.current.key;
  }

  async function perform(task: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setProblem(undefined);
    try { await task(); } catch (error) { setProblem(error); }
    finally { setBusy(false); }
  }

  return <section className="panel stack">
    <div className="split">
      <h2>{listing?.title ?? (listingId ? "Listing details" : "New listing draft")}</h2>
      <Button variant="ghost" disabled={busy} onClick={onBack}>Back to listings</Button>
    </div>
    <Problem value={problem ?? detail.error ?? propertyChoices.error} />
    {!listingId ? (
      propertyChoices.data?.items.length ? <form className="stack" onSubmit={(event) => {
        event.preventDefault();
        const fields = new FormData(event.currentTarget);
        const draft = {
          property_id: fields.get("property"), title: fields.get("title"),
          transaction_type: fields.get("transaction"), description: fields.get("description"),
        };
        void perform(async () => {
          const created = await call<ListingDetail>("owner-create-listing", { workspaceId, draft, intent: key("create", draft) });
          intent.current = undefined;
          setListingId(created.id);
          onChanged();
        });
      }}>
        <label className="field">Property
          <select name="property" required>
            {propertyChoices.data.items.map((item) => <option key={item.id} value={item.id}>{item.title}</option>)}
          </select>
        </label>
        <div className="cluster">
          {propertyChoices.data.next_cursor && <Button variant="ghost" onClick={() => setCursor(propertyChoices.data?.next_cursor)}>More properties</Button>}
          {cursor && <Button variant="ghost" onClick={() => setCursor(undefined)}>First page</Button>}
        </div>
        <label className="field">Transaction type
          <select name="transaction">
            {transactionType.options.map((value) => <option key={value} value={value}>{words(value)}</option>)}
          </select>
        </label>
        <ListingFields />
        <div><Button type="submit" disabled={busy}>Save listing draft</Button></div>
      </form> : <p className="muted">{propertyChoices.isPending ? "Loading available properties…" : "A property record is needed to create a listing."}</p>
    ) : listing && photos ? <>
      <Button variant="ghost" onClick={() => setPhotos(false)}>Back to editor</Button>
      <ListingPhotos listing={listing} workspaceId={workspaceId} saved={async () => {
        await detail.refetch();
        setPhotos(false);
        onChanged();
      }} />
    </> : listing ? <>
      <p className="muted">{words(listing.status)} · {words(listing.transaction_type ?? "")}</p>
      <form className="stack" key={listing.version} onSubmit={(event) => {
        event.preventDefault();
        const fields = new FormData(event.currentTarget);
        void perform(async () => {
          await call("owner-edit-listing", { workspaceId, listingId, version: listing.version,
            draft: { title: fields.get("title"), description: fields.get("description"), details: listingTerms(fields, listing) } });
          setPreview(undefined);
          await detail.refetch();
          onChanged();
        });
      }}>
        <ListingFields listing={listing} />
        <ListingTerms listing={listing} />
        <div><Button variant="secondary" type="submit" disabled={busy}>Save details</Button></div>
      </form>
      <hr className="separator" />
      <div className="split"><strong>Listing media · {listing.media?.length ?? 0}</strong>
        <Button variant="secondary" disabled={busy} onClick={() => {
          setPreview(undefined); setPending(undefined); setPhotos(true);
        }}>Manage media</Button></div>
      {["PUBLISHED","PAUSED"].includes(listing.status)&&
        <ViewingSlots key={"slots-"+listing.id} listingId={listing.id} workspaceId={workspaceId} disabled={busy}/>}
      {listing.transaction_type==="SHORT_LET"&&<HostControls workspaceId={workspaceId} listingId={listing.id} currency={schedule.data?.active?.currency}/>}
      <ListingMarket key={listing.id} listing={listing} workspaceId={workspaceId} disabled={busy}
        saved={async (copy) => {
          setPreview(undefined);
          setPending(undefined);
          if (copy) setListingId(copy.id);
          else await detail.refetch();
          onChanged();
        }} />
      <h3 className="font-bold">Pricing</h3>
      <Problem value={schedule.error} />
      {schedule.data && (schedule.data.active ?
        <p>{schedule.data.active.currency} {new Intl.NumberFormat("en-NG").format(schedule.data.active.base_amount_minor /
          10 ** new Intl.NumberFormat("en-NG", { style: "currency", currency: schedule.data.active.currency }).resolvedOptions().maximumFractionDigits!)} per {schedule.data.active.base_period.toLowerCase()}</p> :
        <form className="stack" onSubmit={(event) => {
          event.preventDefault();
          const fields = new FormData(event.currentTarget);
          void perform(async () => {
            const amount = String(fields.get("amount")).split(".");
            const minor = Number(amount[0]) * 100 + Number((amount[1] ?? "").padEnd(2, "0"));
            await call("listing-set-price", { workspaceId, listingId, version: schedule.data!.version, price: {
              currency: "NGN", base_amount_minor: minor, base_period: fields.get("period"), payment_cycle: fields.get("cycle"),
            } });
            setPreview(undefined);
            await schedule.refetch();
            await detail.refetch();
            onChanged();
          });
        }}>
          <div className="cluster">
            <Field label="Base price in NGN" name="amount" inputMode="decimal" pattern="[0-9]+([.][0-9]{1,2})?" maxLength={15} required />
            <label className="field">Rate period
              <select name="period">{pricePeriod.options.map((value) => <option key={value} value={value}>{words(value)}</option>)}</select>
            </label>
            <label className="field">Payment cycle
              <select name="cycle">{paymentCycle.options.map((value) => <option key={value} value={value}>{words(value)}</option>)}</select>
            </label>
          </div>
          <div><Button variant="secondary" type="submit" disabled={busy}>Save base price</Button></div>
        </form>)}
      <hr className="separator" />
      <div className="cluster">
        <Button variant="secondary" disabled={busy} onClick={() => perform(async () => {
          setPreview(await call("listing-preview", { workspaceId, listingId }));
          setPending(undefined);
        })}>Preview listing</Button>
        {listing.allowed_next_statuses.includes("PAUSED") &&
          <Button variant="ghost" disabled={busy} onClick={() => setPending("pause")}>Pause</Button>}
        {listing.allowed_next_statuses.includes("WITHDRAWN") &&
          <Button variant="ghost" disabled={busy} onClick={() => setPending("withdraw")}>Withdraw</Button>}
        {listing.allowed_next_statuses.includes("ARCHIVED") &&
          <Button variant="ghost" disabled={busy} onClick={() => setPending("archive")}>Archive</Button>}
      </div>
      {preview && <section className="panel stack" aria-label="Publication preview">
        <h3 className="font-bold">{preview.snapshot.title}</h3>
        {preview.snapshot.description && <p>{preview.snapshot.description}</p>}
        {preview.problems.length > 0 && <ul className="list-disc ps-6">{preview.problems.map(({ code, message }, index) => <li key={code + index}>{message}</li>)}</ul>}
        {preview.publishable && canRequestPublication &&
          <div><Button disabled={busy} onClick={() => setPending("publish")}>Review publication</Button></div>}
      </section>}
      {pending && <section className="panel stack" aria-label="Confirm change">
        <p>Confirm that you want to {pending} <strong>{listing.title}</strong> in your personal workspace.</p>
        <div className="cluster">
          <Button disabled={busy} onClick={() => perform(async () => {
            await call("listing-transition", { workspaceId, listingId, transition: pending, intent: key(pending, listingId) });
            intent.current = undefined;
            setPending(undefined);
            setPreview(undefined);
            await detail.refetch();
            onChanged();
          })}>{words(pending)} listing</Button>
          <Button variant="ghost" disabled={busy} onClick={() => setPending(undefined)}>Cancel</Button>
        </div>
      </section>}
    </> : !detail.error && <p role="status">Loading listing…</p>}
  </section>;
}

function ListingFields({ listing }: { listing?: ListingDetail }) {
  return <>
    <Field name="title" label="Listing title" defaultValue={listing?.title} required minLength={5} maxLength={160} />
    <label className="field">Description
      <textarea className="listing-description" name="description" rows={4} maxLength={10_000} defaultValue={listing?.description ?? ""} />
    </label>
  </>;
}

function listingTerms(fields: FormData, listing: ListingDetail) {
  // PATCH replaces the complete details object. Retain all fields outside this form.
  const values: Record<string, unknown> = { ...listing.details };
  for (const [key, value] of fields) {
    if (!key.startsWith("detail.") || typeof value !== "string") continue;
    const field = key.slice(7);
    if (!value.trim()) delete values[field];
    else if (["max_guests", "min_nights", "min_term_months", "max_occupants", "parking_spaces"].includes(field))
      values[field] = Number(value);
    else if (["instant_book", "fenced", "pets_allowed", "smoking_allowed"].includes(field))
      values[field] = value === "true";
    else values[field] = value.trim();
  }
  return values;
}

function ListingTerms({ listing }: { listing: ListingDetail }) {
  const type = listing.transaction_type;
  const terms = listing.details ?? {};
  const number = (name: keyof typeof terms, label: string, max: number, min = 1) =>
    <Field type="number" label={label} name={"detail." + name} defaultValue={String(terms[name] ?? "")}
      min={min} max={max} step={1} />;
  const choice = (name: keyof typeof terms, label: string, choices = ["true", "false"]) =>
    <label className="field">{label}
      <select name={"detail." + name} defaultValue={String(terms[name] ?? "")}>
        <option value="">Unspecified</option>
        {choices.map((option) => <option key={option} value={option}>
          {option === "true" ? "Yes" : option === "false" ? "No" : words(option)}
        </option>)}
      </select>
    </label>;
  return <fieldset className="stack">
    <legend>{words(type ?? "")} details</legend>
    {type === "RENT_LONG_TERM" && <div className="cluster">
      {choice("furnishing", "Furnishing", ["UNFURNISHED", "SEMI_FURNISHED", "FURNISHED"])}
      {number("max_occupants", "Maximum occupants", 200)}
    </div>}
    {(type === "RENT_LONG_TERM" || type === "COMMERCIAL_LEASE" || type === "LAND_LEASE") &&
      number("min_term_months", "Minimum term in months", 600)}
    {type === "SHORT_LET" && <>
      <div className="cluster">{number("max_guests", "Maximum guests", 100)}{number("min_nights", "Minimum nights", 365)}</div>
      <div className="cluster">
        <Field type="time" label="Check-in time" name="detail.check_in_time" defaultValue={terms.check_in_time} />
        <Field type="time" label="Check-out time" name="detail.check_out_time" defaultValue={terms.check_out_time} />
        {choice("instant_book", "Instant booking")}
      </div>
      <label className="field">House rules
        <textarea name="detail.house_rules" rows={3} maxLength={4000} defaultValue={terms.house_rules} />
      </label>
    </>}
    {type === "SALE" && <Field label="Title document type" name="detail.title_document_type"
      pattern="[A-Z][A-Z0-9_]{1,39}" placeholder="CERTIFICATE_OF_OCCUPANCY" defaultValue={terms.title_document_type} />}
    {(type === "LAND_LEASE" || type === "COMMERCIAL_LEASE") &&
      <Field label="Permitted use" name="detail.permitted_use" defaultValue={terms.permitted_use} maxLength={200} />}
    {type === "COMMERCIAL_LEASE" && choice("fit_out", "Fit-out", ["SHELL", "SEMI_FINISHED", "FINISHED"])}
    {type === "LAND_LEASE" && choice("fenced", "Fenced")}
    <div className="cluster">
      {number("parking_spaces", "Parking spaces", 1000, 0)}
      {(type === "SHORT_LET" || type === "RENT_LONG_TERM") && <>
        {choice("smoking_allowed", "Smoking allowed")}{choice("pets_allowed", "Pets allowed")}
      </>}
    </div>
  </fieldset>;
}
