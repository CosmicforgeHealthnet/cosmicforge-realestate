import React, { useEffect, useRef, useState } from "react";
import VolumePrices, { minorPrice } from "./VolumePrices";

function ProductImport({ authorized, workspace, onSaved }) {
  const [preview, setPreview] = useState(null);
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  async function upload(file) {
    setPreview(null);
    setMessage("");
    setError("");
    if (!file) return;
    setPending(true);
    try {
      const rows = JSON.parse(await file.text());
      if (!Array.isArray(rows) || !rows.length || rows.length > 100) throw new Error("Choose a JSON array with 1 to 100 products.");
      const result = await authorized("/vendor/product-imports", {
        method: "POST", key: crypto.randomUUID(), body: { workspace_id: workspace, rows },
      });
      setPreview(result);
    } catch (failure) {
      setError(failure instanceof SyntaxError ? "The file contains invalid JSON." : failure.message);
    } finally { setPending(false); }
  }
  async function commit() {
    setPending(true);
    setError("");
    try {
      const result = await authorized(`/vendor/product-imports/${preview.id}/commit`, { method: "POST", key: crypto.randomUUID() });
      setMessage(`Saved ${result.product_ids.length} private drafts.`);
      setPreview(null);
      onSaved();
    } catch (failure) { setError(failure.message); }
    finally { setPending(false); }
  }
  return <details className="role-details">
    <summary>Import product drafts</summary>
    <p>Choose a JSON array of up to 100 products. Previewing checks your rows and reserves no SKUs.</p>
    <label>Product file<input type="file" accept=".json,application/json" disabled={pending}
      onChange={(event) => { upload(event.target.files[0]); event.target.value = ""; }} /></label>
    {preview && <>
      <p>{preview.row_count} rows checked · {preview.issues.length} errors</p>
      {preview.issues.map((issue) => <p key={issue.row}>Row {issue.row} · {issue.message}</p>)}
      {!preview.issues.length && <button className="primary" disabled={pending} onClick={commit}>Save all drafts</button>}
    </>}
    {message && <p role="status">{message}</p>}
    {error && <p className="error" role="alert">{error}</p>}
  </details>;
}

function label(value) {
  const words = value.toLowerCase().replaceAll("_", " ");
  return words[0].toUpperCase() + words.slice(1);
}

function AttributeField({ field, value }) {
  const props = { name: field.key, required: field.required, defaultValue: value ?? "" };
  const title = label(field.key) + (field.unit ? ` (${field.unit})` : "");
  if (field.type === "enum" || field.type === "boolean") {
    const options = field.options || ["true", "false"];
    return <label>{title}<select {...props}><option value="">Select</option>
      {options.map((option) => <option key={option} value={option}>{label(option)}</option>)}
    </select></label>;
  }
  if (field.type === "enum_set") {
    return <label>{title}<select {...props} multiple defaultValue={value || []}>
      {field.options.map((option) => <option key={option} value={option}>{label(option)}</option>)}
    </select></label>;
  }
  const numeric = ["integer", "decimal"].includes(field.type);
  return <label>{title}<input {...props} type={numeric ? "number" : field.type === "date" ? "date" : "text"}
    min={field.minimum ?? field.minimum_exclusive} max={field.maximum} step={field.type === "decimal" ? "any" : undefined} /></label>;
}

function productAttributes(schema, form, existing) {
  const attributes = {};
  for (const field of schema.attributes) {
    if (field.type === "media_ref_array") {
      if (existing?.[field.key]) attributes[field.key] = existing[field.key];
      continue;
    }
    const value = form.get(field.key);
    if (!value) continue;
    if (field.type === "boolean") attributes[field.key] = value === "true";
    else if (field.type === "enum_set") attributes[field.key] = form.getAll(field.key);
    else if (["integer", "decimal"].includes(field.type)) {
      const number = Number(value);
      if (!Number.isFinite(number) || Math.abs(number) > Number.MAX_SAFE_INTEGER || String(number) !== value.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "")) {
        throw new Error(`Enter ${label(field.key)} as a plain number with fewer significant digits.`);
      }
      attributes[field.key] = number;
    } else attributes[field.key] = value;
  }
  return attributes;
}

function ProductForm({ workspace, schema, product, authorized, onSaved }) {
  const [files, setFiles] = useState(() => [
    ...(product?.media_ids || []).map((id) => ({ id, purpose: "IMAGE" })),
    ...(product?.attributes.certification_refs || []).map((id) => ({ id, purpose: "CERTIFICATION" })),
    ...(product?.attributes.safety_document_refs || []).map((id) => ({ id, purpose: "SAFETY" })),
  ]);
  const [uploading, setUploading] = useState(false);
  const uploads = `/workspaces/${workspace}/product-uploads`;
  const idsFor = (purpose) => files.filter((file) => file.purpose === purpose).map((file) => file.id);
  const scanning = files.some((file) => file.scanning);
  async function checkFile(id) {
    try {
      const { status } = await authorized(`${uploads}/${id}`);
      if (status === "READY") setFiles((list) => list.map((file) => file.id === id ? { ...file, scanning: false } : file));
      else if (["REJECTED", "FAILED", "QUARANTINED"].includes(status)) throw new Error("Media rejected this file. Remove it and try another.");
    } catch (failure) { setError(failure.message); }
  }
  async function upload(file, purpose) {
    if (!file) return;
    setUploading(true);
    setError("");
    try {
      if (file.size > 15 * 1024 * 1024) throw new Error("Choose a file up to 15 MB.");
      const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", await file.arrayBuffer()));
      const checksum = [...digest].map((value) => value.toString(16).padStart(2, "0")).join("");
      const result = await authorized(uploads, { method: "POST", key: crypto.randomUUID(), body: {
        filename: file.name, size_bytes: file.size, mime_type: file.type, checksum_sha256: checksum, purpose,
      } });
      const headers = new Headers(result.upload.headers);
      headers.delete("content-length");
      const response = await fetch(result.upload.url, { method: result.upload.method, headers, body: file });
      if (!response.ok) throw new Error("The upload failed. Try the file again.");
      const id = result.media.media_id;
      await authorized(`${uploads}/${id}/complete`, { method: "POST", key: crypto.randomUUID() });
      setFiles((list) => [...list, { id, purpose, name: file.name, scanning: true }]);
      await checkFile(id);
    } catch (failure) { setError(failure.message); }
    finally { setUploading(false); }
  }
  const [variants, setVariants] = useState(product?.variants || [{ key: crypto.randomUUID() }]);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const lastRequest = useRef(null);
  const fields = schema.attributes.filter((field) => field.type !== "media_ref_array");

  async function save(event) {
    event.preventDefault();
    if (uploading || scanning || pending) return;
    setPending(true);
    setError("");
    try {
      const form = new FormData(event.currentTarget);
      const body = {
        workspace_id: workspace, category_type_id: schema.id, schema_version: schema.schema_version,
        title: form.get("product_title"), description: form.get("product_description"),
        region: form.get("region").trim().toUpperCase(), delivery_terms: form.get("delivery_terms"),
        return_terms: form.get("return_terms"), warranty_terms: form.get("warranty_terms"),
        currency: "NGN", attributes: productAttributes(schema, form, product?.attributes),
        media_ids: idsFor("IMAGE"),
        listing_modes: form.getAll("listing_modes"),
        variants: variants.map((variant, index) => {
          const price = minorPrice(form.get(`price-${index}`));
          return { id: variant.id, sku: form.get(`sku-${index}`), label: form.get(`label-${index}`), price_minor: price };
        }),
      };
      for (const [purpose, field] of [["CERTIFICATION", "certification_refs"], ["SAFETY", "safety_document_refs"]]) {
        const ids = idsFor(purpose);
        if (ids.length) body.attributes[field] = ids;
        else delete body.attributes[field];
      }
      if (product) body.expected_version = product.version;
      const signature = JSON.stringify(body);
      if (lastRequest.current?.signature !== signature) lastRequest.current = { signature, key: crypto.randomUUID() };
      const path = product ? `/vendor/products/${product.id}` : "/vendor/products";
      onSaved(await authorized(path, { method: product ? "PATCH" : "POST", body, key: lastRequest.current.key }));
    } catch (failure) {
      setError(failure.message);
    } finally {
      setPending(false);
    }
  }

  return <form className="details-form" onSubmit={save}>
    <h3>{schema.name}</h3>
    <label>Product title<input name="product_title" defaultValue={product?.title} required minLength={2} maxLength={160} /></label>
    <label>Description<textarea name="product_description" defaultValue={product?.description} rows={3} /></label>
    <details><summary>Location and terms</summary>
      <p>Required for publication along with a description and a scanned photo.</p>
      <label>Region code<input name="region" defaultValue={product?.region} placeholder="NG-LA" maxLength={6} /></label>
      <label>Delivery terms<textarea name="delivery_terms" defaultValue={product?.delivery_terms} maxLength={2000} /></label>
      <label>Return terms<textarea name="return_terms" defaultValue={product?.return_terms} maxLength={2000} /></label>
      <label>Warranty terms<textarea name="warranty_terms" defaultValue={product?.warranty_terms} maxLength={2000} /></label>
    </details>
    <details><summary>Product files ({files.length})</summary>
      <p>Attach up to 20 files. Each file must pass scanning before you save.</p>
      {["IMAGE", "CERTIFICATION", "SAFETY"].map((purpose) => <label key={purpose}>
        {purpose === "IMAGE" ? "Product photo" : purpose === "SAFETY" ? "Safety document" : "Certificate"}
        <input type="file" accept={purpose === "IMAGE" ? "image/jpeg,image/png,image/webp" : "application/pdf"}
          disabled={uploading || pending || files.length >= 20}
          onChange={(event) => { upload(event.target.files[0], purpose); event.target.value = ""; }} />
      </label>)}
      {uploading && <p role="status">Uploading…</p>}
      {files.map((file) => <p key={file.id}>
        {file.name || label(file.purpose)} · {file.scanning ? "Scan pending" : "Ready"}
        {file.scanning && <button className="link" type="button" onClick={() => checkFile(file.id)}>Check scan</button>}
        <button className="link" type="button" disabled={pending} onClick={() => setFiles((list) => list.filter((item) => item.id !== file.id))}>Remove file</button>
      </p>)}
    </details>
    <fieldset><legend>Listing modes</legend><div className="inline-actions">
      {schema.publication_policy.candidate_listing_modes.map((mode) => <label key={mode}>
        <input type="checkbox" name="listing_modes" value={mode} defaultChecked={product?.listing_modes.includes(mode)} /> {label(mode)}
      </label>)}
    </div></fieldset>
    <div className="product-fields">{fields.filter((field) => field.required).map((field) =>
      <AttributeField key={field.key} field={field} value={product?.attributes[field.key]} />)}</div>
    <details><summary>Optional product details</summary>
      <div className="product-fields">{fields.filter((field) => !field.required).map((field) =>
        <AttributeField key={field.key} field={field} value={product?.attributes[field.key]} />)}</div>
    </details>
    <fieldset><legend>Variants and prices</legend>
      {variants.map((variant, index) => <div key={variant.key || variant.id} className="product-fields">
        <label>Variant name<input name={`label-${index}`} defaultValue={variant.label} required /></label>
        <label>SKU<input name={`sku-${index}`} readOnly={!!variant.id} defaultValue={variant.sku} required /></label>
        <label>Price in naira<input name={`price-${index}`} inputMode="decimal" pattern="[0-9]+([.][0-9]{1,2})?"
          defaultValue={variant.price_minor ? (variant.price_minor / 100).toFixed(2) : ""} required /></label>
        {variants.length > 1 && <button type="button" className="link" onClick={() => setVariants(variants.filter((item) => item !== variant))}>Remove variant</button>}
      </div>)}
      <button type="button" className="link" disabled={variants.length >= 100} onClick={() => setVariants([...variants, { key: crypto.randomUUID() }])}>Add variant</button>
    </fieldset>
    {error && <p role="alert" className="error">{error}</p>}
    <button className="primary" disabled={pending || scanning || uploading}>{pending ? "Saving…" : "Save product draft"}</button>
  </form>;
}

export default function Products({ workspace, authorized }) {
  const [products, setProducts] = useState([]);
  const [changing, setChanging] = useState(false);
  const [archive, setArchive] = useState(null);
  const [revision, setRevision] = useState(0);
  const [types, setTypes] = useState([]);
  const [editor, setEditor] = useState(null);
  const [pricing, setPricing] = useState(null);
  const [status, setStatus] = useState({ loading: true });
  const activeRequest = useRef(null);
  const id = workspace.workspace_id;
  useEffect(() => {
    const controller = new AbortController();
    const config = { signal: controller.signal };
    Promise.all([authorized(`/vendor/products?workspace_id=${id}`, config), authorized(`/workspaces/${id}/roles`, config)])
      .then(async ([list, roles]) => {
        const categories = roles.items.filter((item) => item.role === "VENDOR" && item.review_state !== "DRAFT");
        const results = await Promise.all(categories.map((item) => authorized(`/categories?role=VENDOR&category_key=${encodeURIComponent(item.category_key)}`, config)));
        if (controller.signal.aborted) return;
        setProducts(list.items);
        setTypes(results.flatMap((result) => result.items));
        setStatus({});
      })
      .catch((failure) => { if (!controller.signal.aborted) setStatus({ error: failure.message }); });
    return () => { controller.abort(); activeRequest.current?.abort(); };
  }, [authorized, id, revision]);

  async function edit(typeID, product) {
    setPricing(null);
    activeRequest.current?.abort();
    const controller = new AbortController();
    activeRequest.current = controller;
    setEditor(null);
    setStatus({});
    if (!typeID) return;
    try {
      const schema = await authorized(`/categories/${typeID}/schema?role=VENDOR`, { signal: controller.signal });
      if (!controller.signal.aborted) setEditor({ schema, product });
    } catch (failure) {
      if (!controller.signal.aborted) setStatus({ error: failure.message });
    }
  }

  function saved(product) {
    setProducts((current) => [product, ...current.filter((item) => item.id !== product.id)]);
    setEditor(null);
    setStatus({ message: `${product.title} saved as a private draft.` });
  }

  async function transition(product, action) {
    setChanging(true);
    setArchive(null);
    setStatus({});
    try {
      const updated = await authorized(`/vendor/products/${product.id}/${action}`, {
        method: "POST", key: crypto.randomUUID(), body: { version: product.version },
      });
      setProducts((current) => current.map((item) => item.id === updated.id ? updated : item));
      setStatus({ message: `${updated.title} · ${label(updated.state)}` });
      setEditor(null);
      setPricing(null);
    } catch (failure) { setStatus({ error: failure.message }); }
    finally { setChanging(false); }
  }

  return <div className="workspace-grid">
    <section className="surface"><h2>{pricing ? "Volume prices" : editor?.product ? "Edit draft" : "New product"}</h2>
      {pricing && <>
        <button className="link" onClick={() => setPricing(null)}>Back to products</button>
        <VolumePrices key={pricing.id} product={pricing} authorized={authorized} />
      </>}
      {status.loading && <p role="status">Loading products…</p>}
      {status.error && <p role="alert" className="error">{status.error}</p>}
      {status.message && <p role="status">{status.message}</p>}
      {!pricing && types.length > 0 && <label>Product type<select value={editor?.schema.id || ""} onChange={(event) => edit(event.target.value)}>
        <option value="">Choose a product type</option>
        {types.map((node) => <option key={node.id} value={node.id}>{node.name}</option>)}
      </select></label>}
      {!types.length && !status.loading && !status.error && <p>Submit your Vendor categories in workspace setup to start a draft.</p>}
      {editor && <ProductForm key={editor.product?.id || editor.schema.id} {...editor} workspace={id} authorized={authorized} onSaved={saved} />}
      {!pricing && !editor && types.length > 0 && <ProductImport key={id} workspace={id} authorized={authorized}
        onSaved={() => setRevision((value) => value + 1)} />}
    </section>
    <aside className="surface drafts"><h2>Your products</h2>
      {products.map((product) => <article key={product.id}><h3>{product.title}</h3>
        <span className="state">{label(product.state || "DRAFT")}</span>
        <p>{product.variants.map((variant) => variant.sku).join(", ")}</p>
        {["DRAFT","REJECTED","PAUSED"].includes(product.state) && <button className="link" disabled={changing} onClick={() => edit(product.category_type_id, product)}>Edit draft</button>}
        {product.state !== "ARCHIVED" && <button className="link" onClick={() => { activeRequest.current?.abort(); setEditor(null); setStatus({}); setPricing(product); }}>Volume prices</button>}
        {!editor && !pricing && product.state !== "ARCHIVED" && <div>
          {product.state === "DRAFT" && <button className="link" disabled={changing} onClick={() => transition(product, "submit")}>Submit for moderation</button>}
          {["UNDER_REVIEW", "PAUSED"].includes(product.state) && <button className="link" disabled={changing} onClick={() => transition(product, "publish")}>Check approval and publish</button>}
          {["UNDER_REVIEW", "PUBLISHED"].includes(product.state) && <button className="link" disabled={changing} onClick={() => transition(product, "pause")}>Pause product</button>}
          {archive !== product.id ? <button className="link" disabled={changing} onClick={() => setArchive(product.id)}>Archive</button> : <>
            <p>Archived products cannot be published again.</p>
            <button disabled={changing} onClick={() => transition(product, "archive")}>Confirm archive</button>
            <button className="link" onClick={() => setArchive(null)}>Cancel</button>
          </>}
        </div>}
      </article>)}
    </aside>
  </div>;
}
