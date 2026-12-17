import React, { useEffect, useState } from "react";
import { SelectProduct } from "./Buyer";

function Product({ item, detailed, displayFee }) {
  const [selected, setSelected] = useState(item.variants[0]?.id);
  const variant = item.variants.find((entry) => entry.id === selected);
  const previous = new URLSearchParams(location.search);
  previous.delete("product");
  const detail = new URLSearchParams(previous);
  detail.set("product", item.id);
  return <article className="profile product">
    {detailed && <a href={`?${previous}`}>Back to products</a>}
    <div><p>{[item.brand, item.region].filter(Boolean).join(" · ")}</p>
      {detailed ? <h1>{item.title}</h1> : <h2><a href={`?${detail}`}>{item.title}</a></h2>}
    </div>
    <p>{item.condition.toLowerCase().replaceAll("_", " ")} · {item.listing_modes.map((mode) => mode.toLowerCase().replaceAll("_", " ")).join(", ")}</p>
    {detailed && <p>{item.description}</p>}
    <label>Variant<select value={selected} onChange={(event) => setSelected(event.target.value)}>
      {item.variants.map((entry) => <option key={entry.id} value={entry.id}>{entry.label}</option>)}
    </select></label>
    {variant && <div className="profile-meta" aria-live="polite">
      <strong>{displayFee(variant.price_minor, item.currency)} per {item.unit.toLowerCase()}</strong>
      <p>{variant.in_stock ? "In stock" : "No stock available for immediate purchase"}</p>
    </div>}
    {variant && <SelectProduct item={item} variant={variant} />}
    {detailed ? <dl>
      <dt>Delivery</dt><dd>{item.delivery_terms}</dd>
      <dt>Returns</dt><dd>{item.return_terms}</dd>
      <dt>Warranty</dt><dd>{item.warranty_terms}</dd>
    </dl> : <a href={`?${detail}`}>View details and terms</a>}
  </article>;
}

export default function Catalogue({ displayFee }) {
  const [result, setResult] = useState({ loading: true });
  const [search, setSearch] = useState(location.search);
  useEffect(() => {
    const pop = () => setSearch(location.search);
    window.addEventListener("popstate", pop);
    return () => window.removeEventListener("popstate", pop);
  }, []);
  function navigate(url) {
    history.pushState(null, "", url);
    setSearch(location.search);
    window.scrollTo(0, 0);
  }
  const params = new URLSearchParams(search);
  const id = params.get("product");
  const query = new URLSearchParams();
  for (const key of ["q","brand","condition","region","category_key","category_type_id","in_stock","cursor"]) {
    if (params.get(key)) query.set(key, params.get(key));
  }
  const endpoint = "/api/v1/marketplace/catalogue/products" + (id ? "/" + encodeURIComponent(id) : "?" + query);
  useEffect(() => {
    const controller = new AbortController();
    setResult({ loading: true });
    fetch(endpoint, { signal: controller.signal, headers: { Accept: "application/json" } })
      .then(async (response) => {
        if (!response.ok) throw new Error(response.status === 404 ? "This product is no longer available." : "Products could not be loaded.");
        const { data } = await response.json();
        if (!controller.signal.aborted) setResult(id ? { items: [data] } : data);
      }).catch((failure) => { if (!controller.signal.aborted) setResult({ error: failure.message }); });
    return () => controller.abort();
  }, [endpoint, id]);
  if (result.next_cursor) params.set("cursor", result.next_cursor);
  return <div onClick={(event) => {
    const link = event.target.closest("a");
    if (!link || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return;
    event.preventDefault();
    navigate(link.href);
  }}>
    {!id && <section className="directory">
      <h1>Find building supplies</h1>
      <p>Compare variants, availability and delivery terms from approved vendors.</p>
      <form className="filters" method="get" key={search} onSubmit={(event) => {
        event.preventDefault();
        navigate("?" + new URLSearchParams(new FormData(event.currentTarget)));
      }}>
        <input type="hidden" name="view" value="products" />
        <label>Product<input name="q" maxLength={150} defaultValue={query.get("q") || ""} placeholder="Search products" /></label>
        <label>Brand<input name="brand" maxLength={150} defaultValue={query.get("brand") || ""} /></label>
        <label>Region code<input name="region" defaultValue={query.get("region") || ""} placeholder="NG-LA" maxLength={6} /></label>
        <label>Condition<select name="condition" defaultValue={query.get("condition") || ""}>
          <option value="">All conditions</option>
          {["NEW","USED","REFURBISHED","OPEN_BOX"].map((item) => <option key={item} value={item}>{item.toLowerCase().replaceAll("_"," ")}</option>)}
        </select></label>
        <label>Stock<select name="in_stock" defaultValue={query.get("in_stock") || ""}>
          <option value="">All products</option><option value="true">In stock</option>
        </select></label>
        <div className="filter-actions"><button className="primary">Search</button><a className="reset" href="?view=products">Clear filters</a></div>
      </form>
    </section>}
    <section className="results" aria-label="Products" aria-busy={!!result.loading}>
      {result.loading && <p role="status">Loading products…</p>}
      {result.error && <div className="empty"><p role="alert">{result.error}</p><a href="?view=products">Browse products</a></div>}
      {result.items?.length === 0 && <div className="empty"><h2>No matching products</h2><p>Try a different title, brand or region.</p></div>}
      <div className={id ? "product-detail" : "profile-grid"}>{result.items?.map((item) =>
        <Product key={item.id} item={item} detailed={!!id} displayFee={displayFee} />)}</div>
      {result.next_cursor && <a className="reset" href={`?${params}`}>Next products</a>}
    </section>
  </div>;
}
