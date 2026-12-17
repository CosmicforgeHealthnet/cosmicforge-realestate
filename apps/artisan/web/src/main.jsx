import React, { useEffect, useId, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import Products from "./Products";
import Inventory from "./Inventory";
import "./styles.css";

const prefix = "/api/v1/vendor-artisan";

async function request(path, { method = "GET", body, token, key, signal } = {}) {
  const headers = { Accept: "application/json" };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (token) headers.Authorization = `Bearer ${token}`;
  if (key) headers["Idempotency-Key"] = key;
  const response = await fetch(prefix + path, {
    method, headers, signal, body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (response.status === 204) return null;
  const result = await response.json().catch(() => ({}));
  if (!response.ok) {
    const error = new Error(result.error?.message || "The request could not be completed. Try again.");
    error.status = response.status;
    throw error;
  }
  return result.data;
}

function AuthForm({ onSignIn }) {
  const [email, setEmail] = useState("");
  const [challenge, setChallenge] = useState(null);
  const [code, setCode] = useState("");
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");

  async function submit(event, resend = false) {
    event.preventDefault();
    setPending(true);
    setMessage("");
    try {
      if (challenge && !resend) {
        onSignIn(await request("/auth/otp/verify", { method: "POST", body: { challenge_id: challenge, code } }));
      } else {
        const next = await request("/auth/otp/request", { method: "POST", body: { email, purpose: "ACCESS" } });
        setChallenge(next.challenge_id);
        setCode("");
      }
    } catch (error) {
      setMessage(error.message);
    } finally {
      setPending(false);
    }
  }

  return <section className="surface sign-in" aria-labelledby="sign-in-title">
    <h1 id="sign-in-title">{challenge ? "Check your email" : "Sign in to your provider workspace"}</h1>
    <p>{challenge ? <>Enter the six-digit code sent to <strong>{email}</strong> if the address can receive a code.</> : "Use your email to create an account or return to an existing one."}</p>
    <form onSubmit={submit}>
      {challenge ? <label>Verification code<input required value={code} onChange={(event) => setCode(event.target.value)} inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} autoFocus /></label>
        : <label>Email address<input required type="email" autoComplete="email" value={email} onChange={(event) => setEmail(event.target.value)} /></label>}
      {message && <p className="error" role="alert">{message}</p>}
      <button className="primary" disabled={pending}>{pending ? "Please wait…" : challenge ? "Verify code" : "Send me a code"}</button>
    </form>
    {challenge && <div className="inline-actions">
      <button className="link" disabled={pending} onClick={(event) => submit(event, true)}>Resend code</button>
      <button className="link" disabled={pending} onClick={() => { setChallenge(null); setCode(""); setMessage(""); }}>Change email</button>
    </div>}
  </section>;
}

function Onboarding({ authorized, initialWorkspace, onSelection }) {
  const [options, setOptions] = useState(null);
  const [drafts, setDrafts] = useState([]);
  const [roles, setRoles] = useState([]);
  const [legalType, setLegalType] = useState("");
  const [separateBusiness, setSeparateBusiness] = useState(false);
  const [selectedDraft, selectDraft] = useState(null);
  const [status, setStatus] = useState({});
  const workspaceRequest = useRef(null);
  const activeDraft = drafts.find((draft) => draft.id === selectedDraft);
  const pendingRoles = activeDraft?.roles.filter((role) => activeDraft.applications?.[role]?.state === "DRAFT") || [];
  const additionalRole = activeDraft?.state === "SUBMITTED" && options?.roles.find((role) => !activeDraft.roles.includes(role.key));

  useEffect(() => {
    const controller = new AbortController();
    const config = { signal: controller.signal };
    Promise.all([authorized("/onboarding/options", config), authorized("/onboarding", config)])
      .then(([nextOptions, result]) => {
        setOptions(nextOptions);
        setDrafts(result.items);
        const selected = result.items.find((draft) => draft.workspace_id === initialWorkspace);
        if (selected) {
          selectDraft(selected.id);
          setRoles(selected.roles);
          setLegalType(selected.legal_type);
        }
      })
      .catch((error) => { if (!controller.signal.aborted) setStatus({ error: error.message }); });
    return () => controller.abort();
  }, [authorized, initialWorkspace]);

  function chooseDraft(draft) {
    setRoles(draft.roles);
    setLegalType(draft.legal_type);
    setSeparateBusiness(false);
    selectDraft(draft.id);
    authorized(`/workspaces/${draft.workspace_id}/select`, { method: "POST", key: crypto.randomUUID() })
      .then(onSelection)
      .catch((failure) => setStatus({ error: failure.message }));
  }

  async function save(event) {
    event.preventDefault();
    setStatus({ pending: true });
    try {
      const path = separateBusiness ? "/workspaces" : "/onboarding";
      const body = { legal_type: legalType, roles };
      const signature = JSON.stringify([path, body]);
      if (workspaceRequest.current?.signature !== signature) {
        workspaceRequest.current = { signature, key: crypto.randomUUID() };
      }
      const saved = await authorized(path, { method: "POST", body, key: workspaceRequest.current.key });
      workspaceRequest.current = null;
      setDrafts((existing) => [saved, ...existing.filter((draft) => draft.id !== saved.id)]);
      setStatus({ success: "Workspace draft saved." });
      chooseDraft(saved);
    } catch (error) {
      setStatus({ error: error.message });
    }
  }

  function toggle(role) {
    setRoles((current) => current.includes(role) ? current.filter((value) => value !== role) : [...current, role]);
  }

  async function addRole() {
    setStatus({ pending: true });
    try {
      const updated = await authorized("/roles/applications", {
        method: "POST", body: { workspace_id: activeDraft.workspace_id, role: additionalRole.key }, key: crypto.randomUUID(),
      });
      setDrafts((existing) => existing.map((draft) => draft.id === updated.id ? updated : draft));
      setRoles(updated.roles);
      onSelection(updated);
      setStatus({ success: `${additionalRole.label} application started.` });
    } catch (error) {
      setStatus({ error: error.message });
    }
  }

  async function submitApplications() {
    setStatus({ pending: true });
    try {
      const submitted = await authorized(`/onboarding/${activeDraft.id}/submit`, { method: "POST", key: crypto.randomUUID() });
      setDrafts((existing) => existing.map((draft) => draft.id === submitted.id ? submitted : draft));
      onSelection(submitted);
      setStatus({ success: "Submitted for evidence collection." });
    } catch (error) {
      setStatus({ error: error.message });
    }
  }

  return <div className="workspace-grid">
    <section className="surface">
      <h2>Set up a workspace</h2>
      {!options && !status.error && <p role="status">Loading setup options…</p>}
      {options && <form onSubmit={save}>
        <fieldset>
          <legend>What will you offer?</legend>
          <p>Choose one or both roles.</p>
          <div className="choices">{options.roles.map((role) => <label className="choice" key={role.key}>
            <input type="checkbox" checked={roles.includes(role.key)} onChange={() => toggle(role.key)} />
            <span><strong>{role.label}</strong><small>{role.description}</small></span>
          </label>)}</div>
        </fieldset>
        {roles.length > 0 && <fieldset>
          <legend>Who will operate this workspace?</legend>
          <div className="choices">{options.legal_types.map((type) => <label className="choice" key={type.key}>
            <input type="radio" name="legal-type" value={type.key} checked={legalType === type.key} onChange={() => { setLegalType(type.key); setSeparateBusiness(false); }} required />
            <span><strong>{type.label}</strong><small>{type.description}</small></span>
          </label>)}</div>
        </fieldset>}
        {roles.length > 0 && legalType === "BUSINESS" && drafts.some((draft) => draft.legal_type === "BUSINESS") &&
          <label><input type="checkbox" checked={separateBusiness} onChange={(event) => setSeparateBusiness(event.target.checked)} /> Create a separate company workspace</label>}
        <button className="primary" disabled={status.pending || !roles.length || !legalType}>{status.pending ? "Saving…" : separateBusiness ? "Create company workspace" : "Save workspace draft"}</button>
      </form>}
      {options && activeDraft && <>
        <RoleDetails key={selectedDraft} draft={activeDraft} options={options} authorized={authorized}
          onSave={(updated) => setDrafts((existing) => existing.map((draft) => draft.id === updated.id ? updated : draft))} />
        {additionalRole && <button className="secondary submit-roles" disabled={status.pending} onClick={addRole}>Apply as {additionalRole.label}</button>}
        {pendingRoles.length > 0 && <button className="primary submit-roles" disabled={status.pending || !pendingRoles.every((role) => {
          const details = activeDraft.applications?.[role]?.details;
          return details?.categories?.length && (role === "VENDOR" ? details.merchant_models?.length : details.regions?.length);
        })} onClick={submitApplications}>Submit role applications</button>}
        <WorkspaceVerification key={activeDraft.workspace_id} draft={activeDraft} authorized={authorized}
          onLegalSave={(legalName) => setDrafts((existing) => existing.map((draft) => draft.id === activeDraft.id ? { ...draft, legal_name: legalName } : draft))} />
        <CategoryEvidence key={activeDraft.workspace_id} draft={activeDraft} options={options} authorized={authorized}
          onExpanded={(updated) => {
            setDrafts((existing) => existing.map((draft) => draft.id === updated.id ? updated : draft));
            onSelection(updated);
          }} />
      </>}
      {status.error && <p className="error" role="alert">{status.error}</p>}
      {status.success && <p className="success" role="status">{status.success}</p>}
    </section>
    <aside className="surface drafts" aria-labelledby="drafts-heading">
      <h2 id="drafts-heading">Your workspaces</h2>
      {!drafts.length && <p>Saved workspaces will appear here.</p>}
      {drafts.map((draft) => <article key={draft.id}>
        <span className="state">{draft.state === "SUBMITTED" ? "Applications submitted" : "Draft"}</span>
        <h3>{draft.legal_name || (draft.legal_type === "BUSINESS" ? "Business workspace" : "Individual workspace")}</h3>
        <p>{draft.roles.map((role) => role === "VENDOR" ? "Vendor" : "Artisan").join(" and ")}</p>
        <button className="link" onClick={() => { setStatus({}); chooseDraft(draft); }}>{draft.state === "SUBMITTED" ? "View workspace" : "Resume setup"}</button>
      </article>)}
    </aside>
  </div>;
}

function CategoryEvidence({ draft, options, authorized, onExpanded }) {
  const [chosen, setChosen] = useState("");
  const [revision, setRevision] = useState(0);
  const categories = options.categories.filter(({ role, key }) => {
    const application = draft.applications?.[role];
    return application?.state === "EVIDENCE_REQUIRED" && application.details?.categories?.includes(key);
  });
  if (!categories.length) return null;
  const selected = categories.find((category) => category.key === chosen);
  return <section className="role-details" aria-labelledby="category-evidence">
    <h2 id="category-evidence">Category evidence</h2>
    <label>Submitted category<select value={selected?.key || ""} onChange={(event) => setChosen(event.target.value)}>
      <option value="">Choose a category</option>
      {categories.map((category) => <option key={category.key} value={category.key}>{category.role === "VENDOR" ? "Vendor" : "Artisan"} · {category.label}</option>)}
    </select></label>
    {selected && <WorkspaceVerification key={selected.key} draft={draft} authorized={authorized} category={selected}
      onReview={() => setRevision((value) => value + 1)} />}
    <RoleAccess authorized={authorized} workspace={draft.workspace_id} categories={categories} revision={revision}
      options={options.categories} onExpanded={(updated, key) => { onExpanded(updated); setChosen(key); }} />
  </section>;
}

function RoleAccess({ authorized, workspace, categories, revision, options, onExpanded }) {
  const [items, setItems] = useState([]);
  const [refresh, setRefresh] = useState(0);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [confirm, setConfirm] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    setBusy(true);
    setConfirm("");
    authorized(`/capabilities?workspace_id=${workspace}`, { signal: controller.signal })
      .then((result) => { if (!controller.signal.aborted) setItems(result.items); })
      .catch((failure) => { if (!controller.signal.aborted) { setItems([]); setError(failure.message); } })
      .finally(() => { if (!controller.signal.aborted) setBusy(false); });
    return () => controller.abort();
  }, [authorized, workspace, revision, refresh, categories.length]);

  async function change(role, action, proof, category) {
    setBusy(true);
    setError("");
    try {
      const updated = await authorized(`/roles/${role.role_id}/${action}`, {
        method: "POST", key: crypto.randomUUID(), body: {
          version: role.version, category_case_id: proof, categories: category ? [category] : undefined,
        },
      });
      if (category) onExpanded(updated, category);
    } catch (failure) {
      setError(failure.message);
    } finally {
      setRefresh((value) => value + 1);
    }
  }
  const label = (state) => state.toLowerCase().replaceAll("_", " ");
  return <section className="role-details" aria-label="Role access">
    <h2>Role access</h2>
    {[...new Set(items.map((item) => item.role_id))].map((id) => {
      const entries = items.filter((item) => item.role_id === id);
      const role = entries[0];
      const active = entries.find((entry) => entry.category_state === "ACTIVE");
      const available = options.filter((option) => option.role === role.role && !entries.some((entry) => entry.category_key === option.key));
      return <article key={id}>
        <h3>{role.role === "VENDOR" ? "Vendor" : "Artisan"} · {label(role.role_state)}</h3>
        {entries.map((entry) => <p key={entry.category_key}>
          {categories.find((category) => category.key === entry.category_key)?.label || entry.category_key} · {label(entry.category_state)}
        </p>)}
        {available.length > 0 && ["ACTIVE", "UNDER_REVIEW", "EVIDENCE_REQUIRED"].includes(role.role_state) &&
          <form onSubmit={(event) => {
            event.preventDefault();
            change(role, "categories", undefined, new FormData(event.currentTarget).get("category"));
          }}>
            <label>Additional {label(role.role)} category<select required name="category" disabled={busy}>
              <option value="">Choose a category</option>
              {available.map((option) => <option key={option.key} value={option.key}>{option.label}</option>)}
            </select></label>
            <button type="submit" className="link" disabled={busy}>Request category</button>
          </form>}
        {role.role_state === "ACTIVE" && <button className="link" disabled={busy} onClick={() => change(role, "pause")}>Pause role</button>}
        {role.role_state === "PAUSED" && active && <button className="link" disabled={busy} onClick={() => change(role, "renew", active.category_case_id)}>Resume role</button>}
        {["ACTIVE", "PAUSED", "UNDER_REVIEW", "EVIDENCE_REQUIRED", "REJECTED", "EXPIRED"].includes(role.role_state) &&
          (confirm === id ? <div>
            <p>Withdrawal blocks new work for this role. Existing commitments remain your responsibility. You cannot resume this role yourself.</p>
            <button disabled={busy} onClick={() => change(role, "withdraw")}>Confirm withdrawal</button>
            <button className="link" disabled={busy} onClick={() => setConfirm("")}>Cancel</button>
          </div> : <button className="link" disabled={busy} onClick={() => setConfirm(id)}>Withdraw role</button>)}
      </article>;
    })}
    {error && <p className="error" role="alert">{error}</p>}
    <button className="link" disabled={busy} onClick={() => { setError(""); setRefresh((value) => value + 1); }}>Refresh role access</button>
  </section>;
}

function WorkspaceVerification({ draft, authorized, onLegalSave, category, onReview }) {
  const [verification, setVerification] = useState(null);
  const [review, setReview] = useState(null);
  const [legalDetails, setLegalDetails] = useState(null);
  const [message, setMessage] = useState("");
  const [pending, setPending] = useState(true);
  const [error, setError] = useState("");
  const [mediaID, setMediaID] = useState(null);
  const headingID = useId();
  const workspace = `/workspaces/${draft.workspace_id}`;
  const business = draft.legal_type === "BUSINESS";
  const role = category?.role;
  const categoryKey = category?.key;
  const requirement = categoryKey ? "CATEGORY_ELIGIBILITY" : business ? "BUSINESS_REGISTRATION" : "IDENTITY";

  useEffect(() => {
    const controller = new AbortController();
    const config = { signal: controller.signal };
    const listPath = `${workspace}/verification-cases${role ? `?role=${encodeURIComponent(role)}` : ""}`;
    Promise.all([authorized(workspace, config), authorized(listPath, config)])
      .then(async ([details, { items }]) => {
        const found = items.find((item) => item.requirement_key === requirement && (!categoryKey || item.category_key === categoryKey));
        const current = found?.status === "READBACK_REQUIRED" ? await authorized(`/verification-cases/${found.id}`, config) : found;
        if (controller.signal.aborted) return;
        setLegalDetails(details);
        setVerification(current || null);
      })
      .catch((failure) => { if (!controller.signal.aborted) setError(failure.message); })
      .finally(() => { if (!controller.signal.aborted) setPending(false); });
    return () => controller.abort();
  }, [authorized, workspace, requirement, role, categoryKey, draft.legal_name]);

  useEffect(() => {
    if (!categoryKey || verification?.status !== "VERIFIED") return;
    const controller = new AbortController();
    authorized(`${workspace}/roles`, { signal: controller.signal })
      .then(({ items }) => {
        const current = items.find((item) => item.category_case_id === verification.id);
        if (!controller.signal.aborted && current?.review_state !== "EVIDENCE_REQUIRED") setReview(current?.review_state);
      })
      .catch((failure) => { if (!controller.signal.aborted) setError(failure.message); });
    return () => controller.abort();
  }, [authorized, workspace, verification, categoryKey]);

  function requestReview() {
    return run(async () => {
      const current = await authorized(`/verification-cases/${verification.id}/eligibility-review`, {
        method: "POST", key: crypto.randomUUID(),
      });
      setReview(current.review_state);
      onReview?.();
    });
  }

  async function createCase(id) {
    const details = await authorized(`${workspace}/verification-uploads/${id}`);
    if (details.status !== "READY") {
      setMessage(details.status === "REJECTED" ? "Media rejected the document. Choose a new file." : "The document is still being scanned. Check its status to continue.");
      if (details.status === "REJECTED") setMediaID(null);
      return;
    }
    const body = { requirement_key: requirement, media_ids: [id] };
    if (categoryKey) Object.assign(body, { role, category_key: categoryKey });
    const created = await authorized(`${workspace}/verification-cases`, { method: "POST", key: crypto.randomUUID(), body });
    setVerification(created);
    setMessage("Document attached. Submit the case when it’s ready for review.");
  }

  async function run(action) {
    setPending(true);
    setError("");
    setMessage("");
    try { await action(); }
    catch (failure) { setError(failure.message); }
    finally { setPending(false); }
  }

  async function upload(event) {
    event.preventDefault();
    const file = new FormData(event.currentTarget).get("verification-document");
    if (!file?.size) return;
    if (file.size > 15 * 1024 * 1024) { setError("Choose a document under 15 MB."); return; }
    await run(async () => {
      const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", await file.arrayBuffer()));
      const checksum = [...digest].map((value) => value.toString(16).padStart(2, "0")).join("");
      const body = {
        filename: file.name, mime_type: file.type, size_bytes: file.size, checksum_sha256: checksum,
      };
      if (categoryKey) Object.assign(body, { purpose: requirement, role, category_key: categoryKey });
      const result = await authorized(`${workspace}/verification-uploads`, { method: "POST", key: crypto.randomUUID(), body });
      const headers = new Headers(result.upload.headers);
      headers.delete("content-length");
      const sent = await fetch(result.upload.url, { method: result.upload.method, body: file, headers });
      if (!sent.ok) throw new Error("Media could not accept this upload. Try the file again.");
      const id = result.media.media_id;
      await authorized(`${workspace}/verification-uploads/${id}/complete`, { method: "POST" });
      setMediaID(id);
      await createCase(id);
    });
  }

  async function saveLegalDetails(event) {
    event.preventDefault();
    const body = Object.fromEntries(new FormData(event.currentTarget));
    body.expected_version = legalDetails.version;
    await run(async () => {
      const saved = await authorized(workspace, { method: "PATCH", key: crypto.randomUUID(), body });
      setLegalDetails(saved);
      onLegalSave(saved.legal_name);
      setMessage("Legal details saved.");
    });
  }

  async function checkCase(submit) {
    await run(async () => {
      const path = `/verification-cases/${verification.id}`;
      setVerification(await authorized(submit ? `${path}/submit` : `${path}/refresh`, { method: "POST", key: crypto.randomUUID() }));
    });
  }

  return <section className={category ? "category-proof" : "role-details"} aria-labelledby={headingID}>
    {category ? <h3 id={headingID}>{category.label}</h3> : <h2 id={headingID}>{business ? "Business registration" : "Identity verification"}</h2>}
    {category && legalDetails && !legalDetails.legal_name && <p>Save the workspace legal details before uploading category evidence.</p>}
    {!category && legalDetails && !verification && <form onSubmit={saveLegalDetails}>
      <label>{business ? "Registered business name" : "Legal name"}<input name="legal_name" maxLength={160} minLength={2} defaultValue={legalDetails.legal_name} required /></label>
      {business && <div className="legal-registration">
        <label>Country code<input name="registration_country" maxLength={2} pattern="[A-Za-z]{2}" placeholder="NG" defaultValue={legalDetails.registration_country} required /></label>
        <label>Registry<input name="registration_registry" maxLength={40} placeholder="CAC" defaultValue={legalDetails.registration_registry} required /></label>
        <label>Registration number<input name="registration_number" maxLength={64} defaultValue={legalDetails.registration_number} required /></label>
      </div>}
      <button className="secondary" disabled={pending}>Save legal details</button>
    </form>}
    {verification && <div className="case-summary">
      <p>Status <strong>{verification.status.toLowerCase().replaceAll("_", " ")}</strong></p>
      {category && verification.status === "VERIFIED" && <>
        {review && <p role="status">Category review <strong>{review.toLowerCase().replaceAll("_", " ")}</strong></p>}
        {(!review || review === "UNDER_REVIEW") && <button className="primary" disabled={pending} onClick={requestReview}>
          {review ? "Check review decision" : "Request category review"}
        </button>}
      </>}
      {verification.registry_status === "REGISTRATION_CONFLICT" && <p className="error" role="alert">This registration is already verified for another workspace.</p>}
      <div className="inline-actions">
        {verification.status === "DRAFT" && <button className="primary" disabled={pending} onClick={() => checkCase(true)}>Submit for verification</button>}
        <button className="secondary" disabled={pending} onClick={() => checkCase(false)}>Check case status</button>
      </div>
    </div>}
    {!verification && legalDetails?.legal_name && (mediaID ? <button className="secondary" disabled={pending} onClick={() => run(() => createCase(mediaID))}>Check scan status</button> : <form onSubmit={upload}>
      <label>{category ? "Category evidence document" : business ? "Business registration document" : "Identity document"}<input name="verification-document" type="file" accept="application/pdf,image/jpeg,image/png" required /></label>
      <button className="secondary" disabled={pending}>{pending ? "Please wait…" : "Upload document"}</button>
    </form>)}
    {message && <p role="status">{message}</p>}
    {error && <p className="error" role="alert">{error}</p>}
  </section>;
}

function RoleDetails({ draft, options, authorized, onSave }) {
  return <section className="role-details" aria-labelledby="application-details">
    <h2 id="application-details">Role application details</h2>
    {draft.roles.map((role) => {
      const state = draft.applications?.[role]?.state;
      if (state === "DRAFT") return <RoleDetailsForm key={role} draft={draft} role={role} options={options} authorized={authorized} onSave={onSave} />;
      return <p key={role}><strong>{role === "VENDOR" ? "Vendor" : "Artisan"}</strong> · {state?.toLowerCase().replaceAll("_", " ")}</p>;
    })}
  </section>;
}

function RoleDetailsForm({ draft, role, options, authorized, onSave }) {
  const [status, setStatus] = useState({});
  const application = draft.applications?.[role];
  if (!application) return null;
  const vendor = role === "VENDOR";
  const title = vendor ? "Vendor" : "Artisan";
  const details = application.details;
  const categories = options.categories.filter((option) => option.role === role);

  async function save(event) {
    event.preventDefault();
    setStatus({ pending: true });
    const form = new FormData(event.currentTarget);
    const values = { categories: form.getAll("categories") };
    const commaSeparated = (key) => String(form.get(key) || "").split(",").map((item) => item.trim()).filter(Boolean);
    if (vendor) values.merchant_models = form.getAll("merchant_models");
    else {
      values.regions = commaSeparated("regions").map((value) => value.toUpperCase());
      values.skills = commaSeparated("skills").map((value) => value.toLowerCase());
      if (form.get("crew_capacity")) values.crew_capacity = Number(form.get("crew_capacity"));
    }
    try {
      onSave(await authorized(`/onboarding/${draft.id}/role-details/${role}`, {
        method: "PUT", body: { expected_version: application.version, details: values }, key: crypto.randomUUID(),
      }));
      setStatus({ success: `${title} details saved.` });
    } catch (error) {
      setStatus({ error: error.message });
    }
  }

  return <form className="details-form" onSubmit={save} key={application.version}>
    <h3>{title}</h3>
    <label>{title} categories<select name="categories" multiple size={5} defaultValue={details.categories || []}>
      {categories.map((category) => <option key={category.key} value={category.key}>{category.label}</option>)}
    </select></label>
    {vendor ? <fieldset>
      <legend>Merchant models</legend>
      <div className="inline-actions">{options.merchant_models.map((model) => <label key={model}><input name="merchant_models" value={model} type="checkbox" defaultChecked={details.merchant_models?.includes(model)} /> {model.toLowerCase()}</label>)}</div>
    </fieldset> : <>
      <label>Region codes<input name="regions" placeholder="NG-LA, NG-FC" defaultValue={details.regions?.join(", ")} /></label>
      <label>Skills<input name="skills" placeholder="pipe-fitting, leak-detection" defaultValue={details.skills?.join(", ")} /></label>
      <label>Crew capacity<input name="crew_capacity" type="number" min="1" max="10000" step="1" defaultValue={details.crew_capacity} /></label>
    </>}
    <button className="secondary" disabled={status.pending}>{status.pending ? "Saving…" : `Save ${title} details`}</button>
    {status.error && <p className="error" role="alert">{status.error}</p>}
    {status.success && <p className="success" role="status">{status.success}</p>}
  </form>;
}

function ArtisanWork({ authorized }) {
  const [result, setResult] = useState(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    const config = { signal: controller.signal };
    Promise.all([authorized("/work-requests", config), authorized("/quote-requests", config), authorized("/owner-work-requests", config)])
      .then((data) => {
        setResult(data.map((response) => response?.items || []));
      }).catch((failure) => { if (!controller.signal.aborted) setError(failure.message); });
    return () => controller.abort();
  }, [authorized]);
  if (error) return <p className="error" role="alert">{error}</p>;
  if (!result) return <p role="status">Loading Artisan work…</p>;
  function updateWork(index, entry) {
    setResult((current) => current.map((group, groupIndex) => groupIndex === index
      ? group.map((item) => item.id === entry.id ? entry : item)
      : group));
  }
  return <div className="work-grid">{["Business assignments", "Business quote requests", "Owner maintenance"].map((title, index) => <section className="surface" key={title}>
    <h2>{title}</h2>
    {result[index].length ? <ul className="records">{result[index].map((item) => <li key={item.id}><strong>{item.title || "Work request"}</strong><span>{String(item.state || item.status || "").replaceAll("_", " ")}</span>
      {index === 0 && item.state === "OFFERED" && <AssignmentResponse authorized={authorized} item={item} onUpdate={(entry) => updateWork(index, entry)} />}
      {index === 2 && item.accepting_quotes && <OwnerQuoteForm authorized={authorized} item={item} onQuote={(quote) => updateWork(index, { ...item, my_quote: quote, accepting_quotes: false })} />}
      {index === 2 && item.my_quote && <p className="job-payment">{item.my_quote.selected ? "Quote accepted" : "Quote sent"}</p>}
      {index === 2 && item.assigned_to_me && item.job_id && <OwnerJobPayment authorized={authorized} id={item.id} />}
    </li>)}</ul> : <p>No requests to display.</p>}
  </section>)}</div>;
}

function AssignmentResponse({ authorized, item, onUpdate }) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  async function respond(action) {
    setPending(true);
    setError("");
    try {
      onUpdate(await authorized(`/work-requests/${item.id}/${action}`, { method: "POST", key: crypto.randomUUID(), body: { version: item.version } }));
    } catch (failure) {
      setError(failure.message);
    } finally {
      setPending(false);
    }
  }

  return <div className="job-payment">
    <div className="inline-actions assignment-actions">
      <button className="primary" disabled={pending} onClick={() => respond("accept")}>Accept</button>
      <button className="secondary" disabled={pending} onClick={() => respond("decline")}>Decline</button>
    </div>
    {error && <p className="error" role="alert">{error}</p>}
  </div>;
}

function OwnerQuoteForm({ authorized, item, onQuote }) {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  async function submit(event) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const [whole, fraction = ""] = String(form.get("amount")).split(".");
    const amount = Number(BigInt(whole) * 100n + BigInt(fraction.padEnd(2, "0")));
    if (!Number.isSafeInteger(amount) || amount <= 0) {
      setError("Enter a positive amount within the supported range.");
      return;
    }
    setPending(true);
    setError("");
    try {
      onQuote(await authorized(`/owner-work-requests/${item.id}/quotes`, { method: "POST", key: crypto.randomUUID(), body: {
        scope: String(form.get("scope")).trim(), amount_minor: amount, currency: "NGN", warranty_days: Number(form.get("warranty")),
      } }));
    } catch (failure) {
      setError(failure.message);
    } finally {
      setPending(false);
    }
  }

  return <div className="job-payment">
    <button className="link" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Close quote form" : "Prepare a quote"}</button>
    {open && <form onSubmit={submit}>
      <label>Scope of work<textarea name="scope" maxLength={4000} required rows={3} /></label>
      <label>Amount in naira<input name="amount" inputMode="decimal" pattern="[0-9]{1,12}(\.[0-9]{1,2})?" placeholder="35000.00" required /></label>
      <label>Warranty days<input name="warranty" type="number" min="0" max="3650" defaultValue="0" required /></label>
      <button className="primary" disabled={pending}>{pending ? "Sending…" : "Send quote"}</button>
      {error && <p className="error" role="alert">{error}</p>}
    </form>}
  </div>;
}

function OwnerJobPayment({ authorized, id }) {
  const [payment, setPayment] = useState(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  async function check() {
    setPending(true);
    setError("");
    try { setPayment(await authorized(`/owner-work-requests/${id}/payment`)); }
    catch (failure) { setPayment(null); setError(failure.message); }
    finally { setPending(false); }
  }

  function refundAmount() {
    const format = new Intl.NumberFormat(undefined, { style: "currency", currency: payment.currency });
    return format.format(payment.confirmed_refund_minor / 10 ** format.resolvedOptions().maximumFractionDigits);
  }

  return <div className="job-payment">
    <button className="link" disabled={pending} onClick={check}>{pending ? "Checking…" : "Check payment status"}</button>
    {error && <p className="error" role="alert">{error}</p>}
    {payment && <dl className="payment-facts">
      <dt>Collection</dt><dd>{payment.collection_mode === "PLATFORM" ? "Platform" : "Off platform"}</dd>
      {payment.collection_mode === "PLATFORM" ? <>
        {payment.collection_state && <><dt>Payment status</dt><dd>{payment.collection_state.toLowerCase().replaceAll("_", " ")}</dd></>}
        {payment.settlement_state && <><dt>Settlement</dt><dd>{payment.settlement_state.toLowerCase().replaceAll("_", " ")}</dd></>}
        {payment.refund_pending && <><dt>Refund status</dt><dd>Awaiting confirmation</dd></>}
        {payment.confirmed_refund_minor > 0 && <><dt>Confirmed refund</dt><dd>{refundAmount()}</dd></>}
      </> : <><dt>Receipt acknowledgment</dt><dd>{payment.provider_acknowledged ? "Recorded" : "Pending"}</dd></>}
    </dl>}
  </div>;
}

function App() {
  const session = useRef(null);
  const rotation = useRef(null);
  const [account, setAccount] = useState(null);
  const [tab, setTab] = useState("setup");
  const vendor = account?.active_workspace?.roles?.includes("VENDOR");
  const [error, setError] = useState("");
  const authorized = React.useCallback(async (path, config = {}) => {
    const original = session.current?.access_token;
    try {
      return await request(path, { ...config, token: original });
    } catch (failure) {
      if (failure.status !== 401 || !session.current?.refresh_token) throw failure;
      if (session.current.access_token === original) {
        if (!rotation.current) {
          rotation.current = request("/auth/refresh", { method: "POST", body: { refresh_token: session.current.refresh_token } })
            .then((updated) => { session.current = updated; })
            .catch((refreshError) => { session.current = null; setAccount(null); throw refreshError; })
            .finally(() => { rotation.current = null; });
        }
        await rotation.current;
      }
      return request(path, { ...config, token: session.current?.access_token });
    }
  }, []);

  async function signedIn(tokens) {
    session.current = tokens;
    try {
      setAccount(await authorized("/me"));
      setTab("setup");
      setError("");
    } catch (failure) {
      session.current = null;
      setError(failure.message);
    }
  }

  async function signOut() {
    try {
      await authorized("/auth/logout-all", { method: "POST" });
      session.current = null;
      setAccount(null);
      setError("");
    } catch (failure) {
      setError(failure.message);
    }
  }

  return <>
    <header className="topbar"><div className="frame header-content">
      <a className="brand" href="/" aria-label="CosmicForge provider home"><span className="brand-mark" aria-hidden="true">CF</span><span>CosmicForge <small>Vendor &amp; Artisan</small></span></a>
      {account && <button className="secondary" onClick={signOut}>Sign out of all sessions</button>}
    </div></header>
    <main className="frame">
      {error && <p className="error" role="alert">{error}</p>}
      {!account ? <AuthForm onSignIn={signedIn} /> : <>
        <div className="intro"><h1>Provider workspace</h1><p>{account.email}</p></div>
        <nav className="tabs" aria-label="Provider sections">
          <button aria-pressed={tab === "setup"} onClick={() => setTab("setup")}>Workspace setup</button>
          {vendor && <button aria-pressed={tab === "products"} onClick={() => setTab("products")}>Products</button>}
          {vendor && <button aria-pressed={tab === "inventory"} onClick={() => setTab("inventory")}>Inventory</button>}
          {account.roles?.includes("ARTISAN") && <button aria-pressed={tab === "artisan"} onClick={() => setTab("artisan")}>Artisan work</button>}
        </nav>
        {tab === "setup" && <Onboarding authorized={authorized} initialWorkspace={account.active_workspace?.workspace_id}
          onSelection={(activeWorkspace) => setAccount((current) => current && ({ ...current, active_workspace: activeWorkspace }))} />}
        {tab === "products" && vendor && <Products workspace={account.active_workspace} authorized={authorized} />}
        {tab === "inventory" && vendor && <Inventory workspace={account.active_workspace} authorized={authorized} />}
        {tab === "artisan" && <ArtisanWork authorized={authorized} />}
      </>}
    </main>
  </>;
}

createRoot(document.getElementById("root")).render(<App />);
