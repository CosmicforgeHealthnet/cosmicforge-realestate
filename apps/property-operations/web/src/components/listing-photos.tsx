"use client";

import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import { inspectEvidence, sendEvidence, signedUpload } from "@/lib/media-upload";
import type { ListingDetail } from "@/lib/listing-contracts";
import type { Photo } from "@/lib/photo-data";
import type { EvidenceFile } from "@/lib/verification-data";
import { Button, Field, Problem } from "./ui";
import { words } from "./dashboard";

export function ListingPhotos({ workspaceId, listing, saved }: {
  workspaceId: string; listing: ListingDetail; saved: () => Promise<void>;
}) {
  const target = { workspaceId, propertyId: listing.property_id };
  const photos = useQuery({
    queryKey: ["property-photos", workspaceId, listing.property_id],
    queryFn: ({ signal }) => call<Photo[]>("property-photos", target, signal),
  });
  const [picked, setPicked] = useState(() => [...(listing.media ?? [])]
    .sort((a, b) => Number(b.is_cover) - Number(a.is_cover) || a.position - b.position).map((row) => row.media_id));
  const [scan, setScan] = useState<EvidenceFile>();
  const [pending, setPending] = useState<string>();
  const [transferring, setTransferring] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const [caption, setCaption] = useState("");
  const [remove, setRemove] = useState<Photo>();
  const controller = useRef<AbortController | null>(null);
  const intents = useRef(new Map<string, string>());
  function intent(value: string) {
    if (!intents.current.has(value)) intents.current.set(value, crypto.randomUUID());
    return intents.current.get(value)!;
  }
  useEffect(() => () => controller.current?.abort(), []);
  async function perform(task: (signal: AbortSignal) => Promise<void>) {
    if (busy) return;
    const pending = new AbortController();
    controller.current = pending;
    setBusy(true);
    setProblem(undefined);
    try { await task(pending.signal); }
    catch (e) { if (!pending.signal.aborted) setProblem(e); }
    finally { setBusy(false); setTransferring(false); }
  }
  async function complete(mediaId: string, signal: AbortSignal) {
    const file = await call<EvidenceFile>("photo-complete", { ...target, mediaId, intent: intent("complete:" + mediaId) }, signal);
    setPending(undefined);
    setScan(file);
  }
  return <section className="stack" aria-label="Listing photos">
    <h3>Listing photos</h3>
    <p className="muted">Use only images you can publish. Remove private details and location metadata before uploading.</p>
    <Problem value={problem ?? photos.error} />
    {!pending && !scan && <Field type="file" label="Add a property photo" accept="image/jpeg,image/png" disabled={busy}
      onChange={(event) => {
        const selected = event.target.files?.[0];
        event.target.value = "";
        if (!selected) return;
        void perform(async (signal) => {
          setTransferring(true);
          const { bytes, ...metadata } = await inspectEvidence(selected);
          if (!["image/jpeg", "image/png"].includes(selected.type)) throw new Error("Unsupported image");
          const data = await call<{ media: EvidenceFile; upload: unknown }>("photo-upload", {
            ...target, ...metadata, intent: intent("upload:" + metadata.checksum_sha256 + ":" + metadata.filename),
          }, signal);
          await sendEvidence(signedUpload.parse(data.upload), bytes, signal);
          setPending(data.media.media_id);
          await complete(data.media.media_id, signal);
        });
      }} />}
    {busy && <p role="status">Updating photos…</p>}
    {transferring && !pending && !scan && <Button variant="ghost" onClick={() => controller.current?.abort()}>Cancel transfer</Button>}
    {!busy && pending && <Button onClick={() => perform((signal) => complete(pending, signal))}>Retry upload confirmation</Button>}
    {scan && <div className="stack">
      <p role="status">Photo · {words(scan.status)} / Scan · {words(scan.scan_status)}</p>
      <div className="cluster">
        <Button variant="secondary" disabled={busy} onClick={() => perform(async (signal) => {
          setScan(await call<EvidenceFile>("photo-scan", { ...target, mediaId: scan.media_id }, signal));
        })}>Check photo status</Button>
        <Button variant="ghost" disabled={busy} onClick={() => { setScan(undefined); setCaption(""); }}>Discard selection</Button>
      </div>
      {scan.status === "READY" && scan.scan_status === "CLEAN" && <>
        <Field label="Photo caption" value={caption} maxLength={200} onChange={(e) => setCaption(e.target.value)} />
        <Button disabled={busy || !caption.trim()} onClick={() => perform(async (signal) => {
          await call("photo-attach", { ...target, mediaId: scan.media_id, caption, intent: intent("attach:" + scan.media_id + caption) }, signal);
          setCaption(""); setScan(undefined);
          await photos.refetch();
        })}>Attach photo to property</Button>
      </>}
    </div>}
    {photos.isFetching && <p role="status">Checking linked photos…</p>}
    {photos.data && <>
      <p>Choose media for this listing. The first selection is the cover.</p>
      <ul className="section-list">{photos.data.map((item) => {
        const index = picked.indexOf(item.media_id);
        return <li className="split" key={item.id}>
          <label><input type="checkbox" checked={index >= 0} disabled={busy || (index < 0 && (picked.length >= 50 || item.media_status !== "READY"))}
            onChange={(e) => setPicked(e.target.checked ? [...picked, item.media_id] : picked.filter((id) => id !== item.media_id))} />
            {" "}{item.caption || item.media_id} · {words(item.media_status)}{index === 0 ? " · Cover" : index > 0 ? " · " + (index + 1) : ""}
          </label>
          {index > 0 && <Button disabled={busy} variant="ghost" onClick={() => setPicked([item.media_id, ...picked.filter((id) => id !== item.media_id)])}>Make cover</Button>}
          {index < 0 && <Button disabled={busy} variant="ghost" onClick={() => setRemove(item)}>Unlink from property</Button>}
        </li>;
      })}</ul>
      {remove && <div className="stack">
        <p>Unlink {remove.caption || remove.media_id} from the property? This may affect other listings.</p>
        <div className="cluster">
          <Button disabled={busy} onClick={() => perform(async (signal) => {
            await call("photo-remove", { ...target, link: remove.id, intent: intent("remove:" + remove.id) }, signal);
            setRemove(undefined);
            await photos.refetch();
          })}>Confirm unlink</Button>
          <Button disabled={busy} variant="ghost" onClick={() => setRemove(undefined)}>Cancel</Button>
        </div>
      </div>}
      {picked.some((id) => !photos.data.some((row) => row.media_id === id)) &&
        <Button variant="secondary" disabled={busy} onClick={() => setPicked(picked.filter((id) => photos.data.some((row) => row.media_id === id)))}>Remove missing references from selection</Button>}
      <Button disabled={busy || !!pending || !!scan || !!remove} onClick={() => perform(async (signal) => {
        await call("listing-photos", { ...target, listingId: listing.id, version: listing.version, selection: picked }, signal);
        await saved();
      })}>Save listing media</Button>
    </>}
  </section>;
}
