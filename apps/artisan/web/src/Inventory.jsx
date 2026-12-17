import React, { useEffect, useRef, useState } from "react";

function quantity(value) {
  return value.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "");
}

export default function Inventory({ workspace, authorized }) {
  const [inventory, setInventory] = useState(null);
  const [status, setStatus] = useState({});
  const [revision, setRevision] = useState(0);
  const retry = useRef(null);
  const workspaceID = workspace.workspace_id;

  useEffect(() => {
    const controller = new AbortController();
    const config = { signal: controller.signal };
    const load = (path) => authorized(`/vendor/${path}?workspace_id=${workspaceID}`, config);
    Promise.all([load("warehouses"), load("products"), load("inventory"), load("transfers")])
      .then(([warehouses, products, stock, transfers]) => {
        if (controller.signal.aborted) return;
        const variants = products.items.flatMap((product) => product.variants.map((variant) => ({
          ...variant, title: product.title, unit: product.attributes.unit_of_sale,
        })));
        setInventory({ warehouses: warehouses.items, variants, lots: stock.items, transfers: transfers.items });
      })
      .catch((failure) => { if (!controller.signal.aborted) setStatus({ error: failure.message }); });
    return () => controller.abort();
  }, [authorized, workspaceID, revision]);

  async function submit(event, path) {
    event.preventDefault();
    const form = event.currentTarget;
    const body = Object.fromEntries(new FormData(form));
    const creating = path === "warehouses";
    if (path.startsWith("transfers")) {
      if (body.version) body.version = Number(body.version);
    } else if (creating) {
      body.workspace_id = workspaceID;
      body.region = body.region.trim().toUpperCase();
    } else {
      body.unit = inventory.variants.find((variant) => variant.id === body.sku_id).unit;
      if (body.expires_at) body.expires_at = new Date(body.expires_at).toISOString();
      else delete body.expires_at;
    }
    const signature = JSON.stringify([workspaceID, path, body]);
    if (retry.current?.signature !== signature) retry.current = { signature, key: crypto.randomUUID() };
    setStatus({ pending: true });
    try {
      await authorized(`/vendor/${path}`, { method: "POST", key: retry.current.key, body });
      retry.current = null;
      form.reset();
      setRevision((value) => value + 1);
      setStatus({ message: path.startsWith("transfers") ? "Transfer updated." : creating ? "Warehouse added." : "Receipt recorded." });
    } catch (failure) {
      setStatus({ error: failure.message });
    }
  }

  if (!inventory && !status.error) return <p role="status">Loading inventory…</p>;
  return <>
    {status.message && <p role="status" className="success">{status.message}</p>}
    {status.error && <p role="alert" className="error">{status.error}</p>}
    <button className="link" disabled={status.pending} onClick={() => { setStatus({}); setRevision((value) => value + 1); }}>Refresh inventory</button>
    {inventory && <div className="workspace-grid">
      <section className="surface">
        <h2>Stock by batch</h2>
        {!inventory.lots.length && <p>No stock received yet.</p>}
        <ul className="records">{inventory.lots.map((lot) => {
          const variant = inventory.variants.find((item) => item.id === lot.sku_id);
          const warehouse = inventory.warehouses.find((item) => item.id === lot.warehouse_id);
          return <li key={lot.lot_id}>
            <div><strong>{variant?.sku || lot.sku_id}</strong><p>{warehouse?.name} · {lot.batch}</p>
              <span>{lot.owner_ref === "VENDOR" ? "Vendor stock" : "Customer stock"}</span>
            </div>
            <dl className="payment-facts">
              <dt>On hand</dt><dd>{quantity(lot.on_hand)} {lot.unit}</dd>
              <dt>Reserved</dt><dd>{quantity(lot.reserved)}</dd>
              <dt>Available</dt><dd>{quantity(lot.available)}</dd>
              {lot.expires_at && <><dt>Expires</dt><dd>{new Date(lot.expires_at).toLocaleDateString()}</dd></>}
            </dl>
            {lot.owner_ref === "VENDOR" && inventory.warehouses.length > 1 && quantity(lot.available) !== "0" &&
              <details><summary>Transfer stock</summary>
                <form onSubmit={(event) => submit(event, "transfers")}>
                  <input type="hidden" name="lot_id" value={lot.lot_id} />
                  <input type="hidden" name="unit" value={lot.unit} />
                  <label>Destination<select required name="destination_id">
                    {inventory.warehouses.filter((item) => item.id !== lot.warehouse_id).map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
                  </select></label>
                  <label>Transfer quantity<input name="qty" inputMode="decimal" required /></label>
                  <button className="secondary" disabled={status.pending}>Request transfer</button>
                </form>
              </details>}
          </li>;
        })}</ul>
        {inventory.transfers.length > 0 && <section className="role-details">
          <h2>Warehouse transfers</h2>
          {inventory.transfers.map((transfer) => {
            const lot = inventory.lots.find((item) => item.lot_id === transfer.lot_id);
            const name = (id) => inventory.warehouses.find((item) => item.id === id)?.name || id;
            const path = `transfers/${transfer.id}`;
            return <article className="role-details" key={transfer.id}>
              <h3>{transfer.qty} {transfer.unit} · {lot?.batch}</h3>
              <p>{name(lot?.warehouse_id)} → {name(transfer.destination_id)}</p>
              <p>{transfer.state.toLowerCase().replaceAll("_", " ")}</p>
              {transfer.received && <p>Received {transfer.received} {transfer.unit} {transfer.reason}</p>}
              {transfer.state === "REQUESTED" && <div className="inline-actions">
                {["dispatch", "cancel"].map((action) => <form key={action} onSubmit={(event) => submit(event, path + "/" + action)}>
                  <input type="hidden" name="version" value={transfer.version} />
                  <button disabled={status.pending} className="secondary">{action === "dispatch" ? "Dispatch stock" : "Cancel transfer"}</button>
                </form>)}
              </div>}
              {transfer.state === "IN_TRANSIT" && <form onSubmit={(event) => submit(event, path + "/receive")}>
                <input type="hidden" name="version" value={transfer.version} />
                <label>Confirm receiving warehouse<select required name="destination_id">
                  <option value="">Select warehouse</option>
                  {inventory.warehouses.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
                </select></label>
                <label>Received quantity<input required name="qty" inputMode="decimal" /></label>
                <label>Reason for shortage<input name="reason" maxLength={1000} /></label>
                <button className="primary" disabled={status.pending}>Confirm receipt</button>
              </form>}
            </article>;
          })}
        </section>}
      </section>
      <aside className="surface">
        <h2>Receive stock</h2>
        {inventory.warehouses.length && inventory.variants.length ? <form onSubmit={(event) => submit(event, "inventory/receive")}>
          <label>Warehouse<select name="warehouse_id" required>
            {inventory.warehouses.map((item) => <option value={item.id} key={item.id}>{item.name}</option>)}
          </select></label>
          <label>Product variant<select name="sku_id" required>
            {inventory.variants.map((item) => <option key={item.id} value={item.id}>{item.sku} · {item.title} ({item.unit})</option>)}
          </select></label>
          <label>Batch reference<input name="batch" required maxLength={100} /></label>
          <label>Quantity<input name="qty" inputMode="decimal" pattern="[0-9]+([.][0-9]{1,6})?" required /></label>
          <label>Stock owner<select name="owner_ref" required>
            <option value="">Choose owner</option><option value="VENDOR">Vendor</option><option value="CUSTOMER">Customer</option>
          </select></label>
          <label>Expiry (optional)<input type="datetime-local" name="expires_at" /></label>
          <button className="primary" disabled={status.pending}>Record receipt</button>
        </form> : <p>Add a warehouse and a product variant to receive stock.</p>}
        <section className="role-details">
          <h2>Add warehouse</h2>
          <form onSubmit={(event) => submit(event, "warehouses")}>
            <label>Warehouse name<input name="name" minLength={2} maxLength={120} required /></label>
            <label>Region code<input name="region" placeholder="NG-LA" required /></label>
            <label>Street address<input name="address" minLength={3} maxLength={500} required /></label>
            <button className="secondary" disabled={status.pending}>Add warehouse</button>
          </form>
        </section>
      </aside>
    </div>}
  </>;
}
