import React, { useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Catalogue from "./Catalogue";
import BuyerTools from "./Buyer";

const trades = {
  PLUMBING: "Plumbing", ELECTRICAL: "Electrical", CARPENTRY: "Carpentry", MASONRY: "Masonry",
  PAINTING: "Painting", ROOFING: "Roofing", HVAC: "Heating and cooling", APPLIANCE: "Appliance repair",
  CLEANING: "Cleaning", PEST_CONTROL: "Pest control", LANDSCAPING: "Landscaping", SECURITY: "Security",
  GENERATOR: "Generator service", WELDING: "Welding", TILING: "Tiling", GENERAL: "General maintenance",
};

function displayFee(amount, currency) {
  try {
    const format = new Intl.NumberFormat(undefined, { style: "currency", currency });
    const decimals = format.resolvedOptions().maximumFractionDigits;
    return format.format(amount / 10 ** decimals);
  } catch {
    return null;
  }
}

function Profile({ profile }) {
  const initials = profile.display_name.trim().split(/\s+/).slice(0, 2).map((part) => part[0]).join("");
  const fee = profile.callout_fee_minor && profile.fee_currency && displayFee(profile.callout_fee_minor, profile.fee_currency);
  return <article className="profile">
    <div className="profile-heading"><span className="initials" aria-hidden="true">{initials}</span><div><h2>{profile.display_name}</h2><p>{profile.availability === "LIMITED" ? "Limited availability" : "Available"}</p></div></div>
    <ul className="trade-list" aria-label="Trades">{profile.trades.map((trade) => <li key={trade}>{trades[trade] || trade}</li>)}</ul>
    <div className="profile-meta">
      <p>{profile.regions?.join(", ")}</p>
      {fee && <p>Indicative call-out fee <strong>{fee}</strong></p>}
    </div>
  </article>;
}

function App() {
  const products = new URLSearchParams(location.search).get("view") === "products";
  const [query, setQuery] = useState({});
  const [result, setResult] = useState({ loading: true });

  useEffect(() => {
    if (products) return;
    const controller = new AbortController();
    const parameters = new URLSearchParams(query);
    parameters.set("limit", "50");
    setResult({ loading: true });
    fetch(`/api/v1/marketplace/artisans?${parameters}`, { signal: controller.signal, headers: { Accept: "application/json" } })
      .then(async (response) => {
        const result = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(result.error?.message || "The directory could not be loaded.");
        return result.data?.items || [];
      })
      .then((items) => { if (!controller.signal.aborted) setResult({ items }); })
      .catch((error) => { if (!controller.signal.aborted) setResult({ error: error.message }); });
    return () => controller.abort();
  }, [query, products]);

  function search(event) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const filters = {};
    for (const [key, value] of fields) {
      if (value.trim()) filters[key] = value.trim().toUpperCase();
    }
    setQuery(filters);
  }

  return <>
    <header className="topbar"><div className="frame"><a className="brand" href="/"><span className="mark" aria-hidden="true">CF</span><span>CosmicForge <small>Marketplace</small></span></a>
      <nav aria-label="Browse"><a href="?" aria-current={!products ? "page" : undefined}>Artisans</a><a href="?view=products" aria-current={products ? "page" : undefined}>Products</a></nav>
    </div></header>
    <main className="frame">
      {products ? <BuyerTools displayFee={displayFee}><Catalogue displayFee={displayFee} /></BuyerTools> : <>
      <section className="directory" aria-labelledby="directory-title">
        <h1 id="directory-title">Find a verified artisan</h1>
        <p>Browse property services by trade, region and availability.</p>
        <form className="filters" onSubmit={search} onReset={() => setQuery({})}>
          <label>Trade<select name="trade"><option value="">All trades</option>{Object.entries(trades).map(([key, title]) => <option value={key} key={key}>{title}</option>)}</select></label>
          <label>Region code<input name="region" maxLength={6} pattern="[A-Za-z]{2}(-[A-Za-z0-9]{1,3})?" placeholder="NG or NG-LA" /></label>
          <label>Availability<select name="availability"><option value="">Any availability</option><option value="AVAILABLE">Available</option><option value="LIMITED">Limited</option></select></label>
          <div className="filter-actions"><button className="primary">Search</button><button type="reset" className="reset">Clear filters</button></div>
        </form>
      </section>
      <section className="results" aria-label="Artisan directory results" aria-busy={result.loading || false}>
        {result.loading && <p role="status">Searching artisan profiles…</p>}
        {result.error && <div className="empty"><p role="alert">{result.error}</p><button className="reset" onClick={() => setQuery({ ...query })}>Try again</button></div>}
        {result.items?.length === 0 && <div className="empty"><h2>No artisans found</h2><p>Try a different trade or region.</p></div>}
        {result.items?.length > 0 && <>
          <p role="status" className="result-count">Showing {result.items.length} {result.items.length === 1 ? "artisan" : "artisans"}</p>
          <div className="profile-grid">{result.items.map((profile) => <Profile key={profile.profile_id} profile={profile} />)}</div>
        </>}
      </section>
      </>}
    </main>
  </>;
}

createRoot(document.getElementById("root")).render(<App />);
