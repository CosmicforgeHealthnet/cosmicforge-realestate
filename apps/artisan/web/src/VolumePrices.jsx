import React, { useEffect, useState } from "react";

export function minorPrice(value) {
  const [whole, fraction = ""] = value.split(".");
  const price = Number(whole + fraction.padEnd(2, "0"));
  if (!Number.isSafeInteger(price) || price <= 0) throw new Error("Enter a positive price with at most two decimal places.");
  return price;
}

function TierEditor({ product, variant, current, authorized, onSaved }) {
  const [book, setBook] = useState(current);
  const [tiers, setTiers] = useState(() => (current?.tiers || [{ unit_price_minor: variant.price_minor }])
    .map((tier) => ({ ...tier, key: crypto.randomUUID() })));
  const [status, setStatus] = useState({});
  const [preview, setPreview] = useState(null);
  const unit = product.attributes.unit_of_sale;
  const stale = book && book.product_version !== product.version;

  async function save(event) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setStatus({ pending: true });
    setPreview(null);
    try {
      const body = {
        product_version: product.version, sku_id: variant.id, expected_version: book?.version || 0,
        mode: form.get("mode"),
        tiers: tiers.map((tier) => ({
          through_qty: form.get(`limit-${tier.key}`).trim() || undefined,
          unit_price_minor: minorPrice(form.get(`price-${tier.key}`)),
        })),
      };
      const saved = await authorized(`/vendor/products/${product.id}/prices`, { method: "POST", key: crypto.randomUUID(), body });
      setBook(saved);
      onSaved(saved);
      setStatus({ message: "Volume prices saved." });
    } catch (failure) { setStatus({ error: failure.message, dirty: true }); }
  }

  async function calculate(event) {
    event.preventDefault();
    const qty = new FormData(event.currentTarget).get("qty");
    setStatus({ pending: true });
    setPreview(null);
    try {
      setPreview(await authorized("/vendor/quotes/preview", {
        method: "POST", key: crypto.randomUUID(), body: { price_book_id: book.id, qty },
      }));
      setStatus({});
    } catch (failure) { setStatus({ error: failure.message }); }
  }

  return <>
    <form onSubmit={save} className="details-form" onChange={() => { setPreview(null); setStatus({ dirty: true }); }}>
      <label>Volume pricing<select name="mode" defaultValue={book?.mode || "ALL_UNITS"}>
        <option value="ALL_UNITS">Apply the reached tier to every unit</option>
        <option value="MARGINAL">Apply each tier to units in its range</option>
      </select></label>
      {tiers.map((tier, index) => <div key={tier.key} className="product-fields">
        <label>Through quantity ({unit})<input name={`limit-${tier.key}`} inputMode="decimal" defaultValue={tier.through_qty}
          required={index !== tiers.length - 1} placeholder={index === tiers.length - 1 ? "No upper limit" : ""} /></label>
        <label>Unit price in naira<input name={`price-${tier.key}`} inputMode="decimal" required pattern="[0-9]+([.][0-9]{1,2})?"
          defaultValue={tier.unit_price_minor ? (tier.unit_price_minor / 100).toFixed(2) : ""} /></label>
        {tiers.length > 1 && <button className="link" type="button" onClick={() => {
          setTiers(tiers.filter((item) => item.key !== tier.key));
          setStatus({ dirty: true });
          setPreview(null);
        }}>Remove tier</button>}
      </div>)}
      <button className="link" type="button" disabled={tiers.length >= 100 || status.pending} onClick={() => {
        setTiers([...tiers, { key: crypto.randomUUID() }]);
        setStatus({ dirty: true });
        setPreview(null);
      }}>Add tier</button>
      {stale && <p>Review and save the prices for this product version.</p>}
      <button className="primary" disabled={status.pending}>Save volume prices</button>
    </form>
    {status.error && <p className="error" role="alert">{status.error}</p>}
    {status.message && <p role="status">{status.message}</p>}
    {book && !stale && !status.dirty && <form onSubmit={calculate} className="role-details">
      <label>Preview quantity ({unit})<input name="qty" inputMode="decimal" required onChange={() => setPreview(null)} /></label>
      <button className="secondary" disabled={status.pending}>Calculate subtotal</button>
      {preview && <p role="status">Product subtotal <strong>{new Intl.NumberFormat("en-NG", {
        style: "currency", currency: book.currency,
      }).format(preview.subtotal_minor / 100)}</strong> before tax and delivery</p>}
    </form>}
  </>;
}

export default function VolumePrices({ product, authorized }) {
  const [result, setResult] = useState({});
  const [selected, setSelected] = useState(product.variants[0].id);
  useEffect(() => {
    const controller = new AbortController();
    authorized(`/vendor/price-books?product_id=${product.id}`, { signal: controller.signal })
      .then(setResult)
      .catch((failure) => { if (!controller.signal.aborted) setResult({ error: failure.message }); });
    return () => controller.abort();
  }, [authorized, product.id]);
  return <>
    <h3>{product.title}</h3>
    {result.error && <p role="alert" className="error">{result.error}</p>}
    <label>Variant<select value={selected} onChange={(event) => setSelected(event.target.value)}>
      {product.variants.map((variant) => <option key={variant.id} value={variant.id}>{variant.sku} · {variant.label}</option>)}
    </select></label>
    {result.items && <TierEditor key={selected} product={product} authorized={authorized}
      onSaved={(saved) => setResult((previous) => ({ items: [...previous.items.filter((item) => item.sku_id !== saved.sku_id), saved] }))}
      variant={product.variants.find((variant) => variant.id === selected)}
      current={result.items.find((item) => item.sku_id === selected)} />}
  </>;
}
