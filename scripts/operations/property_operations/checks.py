"""Independent aggregate checks for the two origin-local ledgers."""
import json

from catalogue import digest, tables


def dimensions(origin, name, columns, amount):
    # Source party is the legacy owning account or organisation. A financial
    # value is reconciled in its original field, never netted with another field.
    currency = "m.currency"
    if name == "property_supply_orders":
        return "m.principal_id", "m.projection #>> '{terms,currency}'", ""
    if origin == "BUSINESS":
        if name == "reservation_display_conversions":
            currency = "m." + amount.split("_")[0] + "_currency"
        if name in ("budget_lines", "business_project_commitments"):
            currency = "(SELECT currency FROM budgets WHERE id=m.budget_id)"
        if name == "obligation_adjustments":
            currency = "(SELECT currency FROM financial_obligations WHERE id=m.obligation_id)"
        if name == "cashier_shifts":
            currency = "(SELECT currency FROM cash_drawers WHERE id=m.drawer_id)"
        if name in ("cashier_handovers", "cashier_variances"):
            currency = "(SELECT d.currency FROM cashier_shifts s JOIN cash_drawers d ON d.id=s.drawer_id WHERE s.id=m.shift_id)"
        return "m.organisation_id", currency, ""

    if "owner_account_id" in columns:
        return "m.owner_account_id", currency, ""
    if "owner_id" in columns:
        return "m.owner_id", currency, ""
    if name == "owner_project_commitments":
        return "g.owner_id", currency, "LEFT JOIN owner_project_authorizations g ON g.id=m.grant_id"
    parent = {
        "application_participants": "rental_applications g ON g.id=m.application_id",
        "closing_milestones": "sale_transactions g ON g.id=m.sale_id",
        "sale_offers": "sale_transactions g ON g.id=m.sale_id",
        "maintenance_job_events": "maintenance_jobs j ON j.id=m.job_id LEFT JOIN maintenance_requests g ON g.id=j.request_id",
        "manager_permissions": "manager_assignments g ON g.id=m.assignment_id",
        "renewal_terms": "renewal_cases g ON g.id=m.case_id",
        "rent_obligation_status_history": "rent_obligations g ON g.id=m.obligation_id",
        "fee_definitions": "pricing_versions v ON v.id=m.pricing_version_id LEFT JOIN listings g ON g.id=v.listing_id",
        "service_charge_items": "service_charge_budgets g ON g.id=m.budget_id",
    }.get(name)
    if name in ("maintenance_approvals", "maintenance_change_orders", "maintenance_jobs", "maintenance_quotes"):
        parent = "maintenance_requests g ON g.id=m.request_id"
    if name in ("pricing_versions", "availability_calendar", "shortlet_rates"):
        parent = "listings g ON g.id=m.listing_id"
    currency = {
        "application_participants": "m.income_currency",
        "closing_milestones": "g.currency",
        "maintenance_job_events": "g.currency",
        "manager_proposals": "m.fee_currency",
        "rent_obligation_status_history": "g.currency",
        "service_charge_items": "g.currency",
        "fee_definitions": "v.currency",
    }.get(name, currency)
    if name in ("availability_calendar", "shortlet_rates"):
        currency = "(SELECT min(currency) FROM pricing_versions WHERE listing_id=m.listing_id HAVING count(DISTINCT currency)=1)"
    join = "LEFT JOIN " + parent if parent else ""
    key = "g" if parent else "m"
    return "p.owner_account_id", currency, join + f" LEFT JOIN properties p ON p.id={key}.property_id"


def aggregates(db, database, schema, origin, objects):
    sql = [f'BEGIN READ ONLY; SET LOCAL search_path TO "{schema}";']
    for name, table in tables(objects).items():
        columns = [c["name"] for c in table["columns"]]
        for field in columns:
            if not field.endswith("_minor"):
                continue
            party, currency, join = dimensions(origin, name, columns, field)
            sql.append(f"""SELECT json_build_array('{name}','{field}',p1,c1,count(*),sum(a::numeric))
              FROM (SELECT {party} p1,{currency} c1,m."{field}" a FROM "{name}" m {join}
                    WHERE m."{field}" IS NOT NULL) AS amounts GROUP BY p1,c1;""")
    raw = db.sql(database, "\n".join(sql + ["COMMIT;"]))
    groups = sorted(line for line in raw.splitlines() if line)
    if any(not party or not currency for _, _, party, currency, _, _ in map(json.loads, groups)):
        raise ValueError(f"{origin}: monetary values lack a source party or unambiguous currency")
    return {"groups": len(groups), "sha256": digest(groups)}


def ancestry(db, database, schema, origin):
    if origin == "OWNER":
        edges = """SELECT property_id scope,id child,parent_unit_id parent
                   FROM property_units WHERE parent_unit_id IS NOT NULL"""
        missing = """SELECT FROM edges e WHERE NOT EXISTS
                      (SELECT FROM property_units p WHERE p.id=e.parent AND p.property_id=e.scope)"""
    else:
        edges = """SELECT organisation_id scope,child_id child,parent_id parent
                   FROM inventory_edges WHERE relation='CONTAINS'"""
        missing = """SELECT FROM edges e WHERE NOT EXISTS
                       (SELECT FROM inventory_nodes n WHERE n.id=e.parent AND n.organisation_id=e.scope)
                     OR NOT EXISTS
                       (SELECT FROM inventory_nodes n WHERE n.id=e.child AND n.organisation_id=e.scope)"""
    raw = db.sql(database, f"""BEGIN READ ONLY; SET LOCAL search_path TO "{schema}";
       WITH RECURSIVE edges AS ({edges}),
       path AS (
         SELECT scope,child,parent,ARRAY[child] seen FROM edges
         UNION ALL
         SELECT a.scope,a.child,e.parent,a.seen || a.parent FROM path a
           JOIN edges e ON a.scope=e.scope AND a.parent=e.child WHERE NOT a.parent=ANY(a.seen)
       )
       SELECT json_build_array((SELECT count(*) FROM edges),count(*),
            EXISTS({missing}) OR EXISTS(SELECT FROM path WHERE parent=ANY(seen))) FROM path;
       COMMIT;""")
    count, pairs, invalid = json.loads(raw)
    if invalid:
        raise ValueError(f"{origin}: invalid inventory ancestry")
    return {"edges": count, "ancestor_pairs": pairs}
