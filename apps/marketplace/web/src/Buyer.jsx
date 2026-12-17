import React, { useContext, useEffect, useState } from "react";

const Buyer = React.createContext(null);
const lists = { "saved-items": "Saved", comparisons: "Compare", "commerce-carts": "Cart" };

async function request(path, { method = "GET", token, body, signal } = {}) {
  const headers = { Accept: "application/json" };
  if (token) headers.Authorization = "Bearer " + token;
  if (body) headers["Content-Type"] = "application/json";
  if (method !== "GET") headers["Idempotency-Key"] = crypto.randomUUID();
  const response = await fetch("/api/v1/marketplace/" + path, { method, headers, signal, body: JSON.stringify(body) });
  const result = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(result.error?.message || "The request failed. Please try again.");
  return result.data;
}

function Account({ onLogin }) {
  const [create, setCreate] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(event) {
    event.preventDefault();
    const { email, password, display_name } = Object.fromEntries(new FormData(event.currentTarget));
    setBusy(true);
    setError("");
    try {
      if (create) {
        await request("auth/register", { method: "POST", body: { email, password, display_name } });
        setCreate(false);
      }
      const result = await request("auth/login", { method: "POST", body: { email, password } });
      onLogin(result.access_token);
    } catch (failure) { setError(failure.message); }
    finally { setBusy(false); }
  }
  return <form className="profile buyer-controls" onSubmit={submit}>
    {create && <label>Display name<input name="display_name" required autoComplete="name" /></label>}
    <label>Email<input type="email" name="email" required autoComplete="email" /></label>
    <label>Password<input type="password" name="password" required autoComplete={create ? "new-password" : "current-password"} /></label>
    <button className="primary" disabled={busy}>{create ? "Create account" : "Sign in"}</button>
    <button className="reset" type="button" disabled={busy} onClick={() => setCreate(!create)}>{create ? "Use existing account" : "Register"}</button>
    {error && <p role="alert">{error}</p>}
  </form>;
}

export function SelectProduct({ item, variant }) {
  const { token, open } = useContext(Buyer);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function add(list) {
    if (!token) { open("login"); return; }
    setBusy(true);
    setError("");
    try {
      await request(list, { method: "POST", token, body: {
        product_id: item.id, product_version: item.version, variant_id: variant.id, quantity: "1",
      } });
      open(list);
    } catch (failure) { setError(failure.message); }
    finally { setBusy(false); }
  }
  return <div className="buyer-controls">
    <button className="primary" disabled={busy || !variant.in_stock} onClick={() => add("commerce-carts")}>Add to cart</button>
    <button className="reset" disabled={busy} onClick={() => add("saved-items")}>Save</button>
    <button className="reset" disabled={busy} onClick={() => add("comparisons")}>Compare</button>
    {error && <p role="alert">{error}</p>}
  </div>;
}

function Selection({ line, list, token, displayFee, refresh }) {
  const [product, setProduct] = useState();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    request("catalogue/products/" + line.product_id, { signal: controller.signal })
      .then((item) => { if (!controller.signal.aborted) setProduct(item); })
      .catch(() => { if (!controller.signal.aborted) setProduct(null); });
    return () => controller.abort();
  }, [line.product_id]);
  const variant = product?.variants.find((entry) => entry.id === line.variant_id);
  async function change(method, body) {
    setBusy(true);
    try {
      await request(list + "/" + line.id, { method, body, token });
      refresh();
    } catch (failure) { setError(failure.message); }
    finally { setBusy(false); }
  }
  return <article className="profile product">
    {product === undefined ? <p>Checking availability…</p> : !variant ? <p>Product unavailable</p> : <>
      <h2>{product.title}</h2>
      <p>{variant.label} · {product.region}</p>
      <strong>{displayFee(variant.price_minor, product.currency)} per {product.unit.toLowerCase()}</strong>
      <p>{variant.in_stock ? "In stock" : "No stock available"}</p>
      {product.version !== line.product_version && <p role="alert">This product has changed. Check its current terms.</p>}
      <dl><dt>Delivery</dt><dd>{product.delivery_terms}</dd><dt>Returns</dt><dd>{product.return_terms}</dd><dt>Warranty</dt><dd>{product.warranty_terms}</dd></dl>
      {list === "commerce-carts" && <form className="buyer-controls" onSubmit={(event) => {
        event.preventDefault();
        change("PATCH", { product_id: product.id, product_version: product.version, variant_id: variant.id,
          version: line.version, quantity: new FormData(event.currentTarget).get("quantity") });
      }}>
        <label>Quantity<input inputMode="decimal" name="quantity" required defaultValue={line.quantity} /></label>
        <button className="primary" disabled={busy || !variant.in_stock}>Update quantity</button>
      </form>}
    </>}
    <button className="reset" disabled={busy} onClick={() => change("DELETE")}>Remove</button>
    {error && <p role="alert">{error}</p>}
  </article>;
}

function CartSubtotal({ items, token, displayFee }) {
  const [checkout, setCheckout] = useState(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [now, setNow] = useState(Date.now);
  const quote = checkout?.quote;
  useEffect(() => {
    if (!quote) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [quote]);
  async function run(cancel) {
    setBusy(true);
    setError("");
    try {
      let current = checkout;
      if (!current) {
        current = await request("commerce-checkouts", { method: "POST", token,
          body: { cart_line_ids: items.map((item) => item.id) } });
        setCheckout(current);
      }
      const path = `commerce-checkouts/${current.id}/${cancel ? "cancel" : "quote"}`;
      const updated = await request(path, { method: "POST", token, body: { version: current.version } });
      setNow(Date.now());
      setCheckout(cancel ? null : updated);
    } catch (failure) { setError(failure.message); }
    finally { setBusy(false); }
  }
  return <section className="profile product">
    <h2>Product subtotal</h2>
    <p>Excludes tax and delivery. A quote does not reserve stock or place an order.</p>
    {items.length > 50 ? <p>Reduce your cart to 50 items to request a quote.</p> :
      !quote ? <button className="primary" disabled={busy} onClick={() => run(false)}>Check stock and prices</button> :
        new Date(quote.expires_at).getTime() <= now ? <p role="status">Quote expired. Cancel this quote to request current prices.</p> : <>
          {quote.lines.map((line) => <div key={line.variant_id}>
            <strong>{line.title} · {line.variant_label}</strong>
            <p>{line.quantity} {line.unit} · {line.pricing_mode.toLowerCase().replaceAll("_", " ")} · {displayFee(line.subtotal_minor, quote.currency)}</p>
          </div>)}
          <strong>{displayFee(quote.subtotal_minor, quote.currency)}</strong>
          <p>Valid until {new Date(quote.expires_at).toLocaleString()}</p>
        </>}
    {checkout && <button className="reset" disabled={busy} onClick={() => run(true)}>Cancel quote</button>}
    {error && <p role="alert">{error}</p>}
  </section>;
}

function Selections({ list, token, displayFee }) {
  const [revision, setRevision] = useState(0);
  const [result, setResult] = useState({});
  useEffect(() => {
    const controller = new AbortController();
    setResult({});
    request(list, { token, signal: controller.signal })
      .then((data) => { if (!controller.signal.aborted) setResult(data); })
      .catch((failure) => { if (!controller.signal.aborted) setResult({ error: failure.message }); });
    return () => controller.abort();
  }, [token, list, revision]);
  return <section className="results">
    <h2>{lists[list]}</h2>
    <p className="result-count">Prices and stock can change. Adding an item does not reserve it.</p>
    {result.error ? <p role="alert">{result.error}</p> : !result.items ? <p>Loading…</p> : !result.items.length ? <p>No products here yet.</p> :
      <div className="profile-grid">{result.items.map((line) => <Selection key={line.id} line={line} list={list} token={token}
        displayFee={displayFee} refresh={() => setRevision((value) => value + 1)} />)}</div>}
    {list === "commerce-carts" && result.items?.length > 0 &&
      <CartSubtotal key={revision} items={result.items} token={token} displayFee={displayFee} />}
  </section>;
}

export default function BuyerTools({ children, displayFee }) {
  const [token, setToken] = useState("");
  const [panel, setPanel] = useState("");
  const [error, setError] = useState("");
  function open(list) {
    setPanel(list);
    window.scrollTo(0, 0);
  }
  async function logout() {
    try {
      await request("auth/logout", { method: "POST", token });
      setToken("");
      setPanel("");
      setError("");
    } catch (failure) { setError(failure.message); }
  }
  return <Buyer.Provider value={{ token, open }}>
    <nav className="buyer-controls" aria-label="Shopping">
      {panel && <button className="reset" onClick={() => open("")}>Back to catalogue</button>}
      {Object.entries(lists).map(([key, title]) => <button key={key} className="reset" aria-pressed={panel === key} onClick={() => open(key)}>{title}</button>)}
      {token ? <button className="reset" onClick={logout}>Sign out</button> : <button className="reset" onClick={() => open("login")}>Customer sign in</button>}
    </nav>
    {error && <p role="alert">{error}</p>}
    {panel && !token && <Account onLogin={(value) => { setToken(value); if (panel === "login") setPanel(""); }} />}
    {panel && token && <Selections key={panel} list={panel} token={token} displayFee={displayFee} />}
    <div hidden={!!panel}>{children}</div>
  </Buyer.Provider>;
}
