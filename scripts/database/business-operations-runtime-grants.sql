\set ON_ERROR_STOP on
-- Run as the authorised owner/operator after successful migrations.
DO $$ BEGIN
 IF current_database()<>'business_operations_db' THEN RAISE EXCEPTION 'Wrong service database'; END IF;
END $$;
GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO cf_business_runtime;
GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO cf_business_runtime;
REVOKE ALL ON goose_db_version FROM cf_business_runtime;
REVOKE UPDATE,DELETE,TRUNCATE ON audit_events,security_events,approval_decisions,staff_membership_history,role_permissions,verification_link_history FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON approval_policies,role_templates,approval_requests,staff_handovers,break_glass_grants FROM cf_business_runtime;
REVOKE INSERT,UPDATE,DELETE,TRUNCATE ON inventory_edge_rules FROM cf_business_runtime;
REVOKE UPDATE,DELETE,TRUNCATE ON inventory_history,inventory_edge_history,space_graphs,digital_twin_refs FROM cf_business_runtime;
REVOKE UPDATE,DELETE,TRUNCATE ON portfolios,developments,development_phases,parcels,properties,buildings,blocks,floors,units,room_types,rooms,facilities,common_areas,assets FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON inventory_nodes,inventory_import_jobs,inventory_import_records,inventory_external_mappings FROM cf_business_runtime;
-- Sections 5â€“7: provider certification is operator-controlled, never a frontend claim.
REVOKE INSERT,UPDATE,DELETE,TRUNCATE ON channel_providers,channel_capabilities FROM cf_business_runtime;
REVOKE UPDATE,DELETE,TRUNCATE ON commercial_history,bulk_rate_scope_links,channel_mapping_previews,channel_event_delivery_keys,channel_commission_rules,content_quality_scores,rate_plan_versions,rate_relations,rate_rules,price_quotes,tax_profiles,listing_versions,listing_media_links,listing_approvals,channel_sync_failures,channel_conflict_decisions,channel_financial_inputs,channel_metrics_snapshots FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON channel_property_mappings,channel_product_mappings,channel_rate_mappings,channel_sync_cursors,compliance_holds,currency_policies,package_components,channel_provider_dispatch,channel_field_authority,channel_content_overrides,listing_templates,inventory_pools,sellable_products,inventory_calendar,inventory_holds,inventory_hold_days,inventory_allotments,inventory_allotment_days,rate_plans,rate_restrictions,promotions,packages,add_ons,bulk_rate_commands,listings,channel_connections,channel_sync_jobs,channel_event_receipts,channel_reservation_refs,channel_conflicts FROM cf_business_runtime;
-- Section 9: immutable accepted obligations and source/decision history.
REVOKE UPDATE,DELETE,TRUNCATE ON reservation_versions,reservation_price_snapshots,reservation_source_refs,reservation_holds,reservation_modifications,reservation_lineage,reservation_financial_credits,reservation_cancellation_obligations,reservation_payment_bindings,reservation_payment_projections,reservation_conflict_decisions,reservation_overbooking_permits,reservation_overbooking_releases FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON reservation_policies,reservation_groups,reservations,reservation_financial_groups,reservation_rooms,reservation_inventory_days,reservation_financial_requests,reservation_risk_projection,reservation_conflicts,reservation_overbooking_policies,waitlist_entries,waitlist_offers FROM cf_business_runtime;
-- Annex D.25/D.37: append-only migration errors, identity continuity and display-conversion snapshots; jobs/records are retained.
REVOKE UPDATE,DELETE,TRUNCATE ON migration_errors,organisation_identity_history,reservation_display_conversions FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON migration_jobs,migration_records,migration_source_keys FROM cf_business_runtime;
-- Assertions fail before an incorrectly privileged role can be certified.
DO $$ BEGIN
 IF has_schema_privilege('cf_business_runtime','public','CREATE')
 OR has_table_privilege('cf_business_runtime','audit_events','UPDATE')
 OR has_table_privilege('cf_business_runtime','goose_db_version','SELECT')
 OR has_table_privilege('cf_business_runtime','inventory_edge_rules','INSERT')
 OR has_table_privilege('cf_business_runtime','inventory_history','UPDATE')
 OR has_table_privilege('cf_business_runtime','reservation_financial_credits','UPDATE')
 OR has_table_privilege('cf_business_runtime','reservation_versions','TRUNCATE')
 OR has_table_privilege('cf_business_runtime','reservation_overbooking_releases','UPDATE')
 THEN RAISE EXCEPTION 'Runtime least-privilege check failed'; END IF;
END $$;

-- RMS observations and model governance: retained evidence is append-only.
REVOKE UPDATE,DELETE,TRUNCATE ON demand_snapshots,booking_pace_snapshots,forecast_runs FROM cf_business_runtime;
REVOKE INSERT,UPDATE,DELETE,TRUNCATE ON forecast_models FROM cf_business_runtime;
REVOKE UPDATE,DELETE,TRUNCATE ON rms_policies,pricing_decisions,pricing_simulations FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON pricing_recommendations FROM cf_business_runtime;
-- Guest/corporate evidence is append-only; protected live records retain
-- versioned lifecycle commands rather than arbitrary deletion.
REVOKE UPDATE,DELETE,TRUNCATE ON customer_accounts_projection,consents,guest_identity_history,corporate_customer_contracts FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON guest_profiles,guest_property_scopes,guest_identity_links,guest_preferences,corporate_customer_profiles,corporate_property_scopes,guest_company_associations FROM cf_business_runtime;
DO $$ BEGIN
 IF has_table_privilege('cf_business_runtime','consents','UPDATE')
 OR has_table_privilege('cf_business_runtime','customer_accounts_projection','DELETE')
 OR has_table_privilege('cf_business_runtime','guest_identity_history','TRUNCATE')
 OR has_table_privilege('cf_business_runtime','corporate_customer_contracts','UPDATE')
 THEN RAISE EXCEPTION 'CRM runtime evidence privileges are excessive';END IF;
END $$;

-- Hospitality evidence and declarations are retained; only versioned owning
-- transitions may update current projections. Payment inputs remain immutable.
REVOKE UPDATE,DELETE,TRUNCATE ON folio_items,folio_payment_references,hospitality_history,hospitality_policies,night_audits,night_audit_exceptions,business_day_closes,business_day_close_reports,cashier_financial_attestations,cashier_variances,cashier_handovers,offline_operation_receipts,offline_reconciliation_tasks,offline_reconciliation_resolutions FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON room_status_current,room_assignments,room_assignment_days,stay_records,folios,guest_requests,access_grant_references,hospitality_business_days,cash_drawers,cashier_shifts FROM cf_business_runtime;

REVOKE UPDATE,DELETE,TRUNCATE ON group_blocks,rooming_lists,master_folios,master_folio_members,event_bookings FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON reservation_groups FROM cf_business_runtime;

REVOKE UPDATE,DELETE,TRUNCATE ON folio_close_reviews,folio_close_review_revocations FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON hospitality_operation_exceptions FROM cf_business_runtime;

REVOKE UPDATE,DELETE,TRUNCATE ON guest_stay_history FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON stay_history_projection FROM cf_business_runtime;

REVOKE UPDATE,DELETE,TRUNCATE ON folio_fiscal_reviews FROM cf_business_runtime;

REVOKE UPDATE,DELETE,TRUNCATE ON hospitality_day_automation_policies,hospitality_day_automation_revocations,hospitality_day_automation_runs FROM cf_business_runtime;

REVOKE UPDATE,DELETE,TRUNCATE ON hospitality_arrival_policies,hospitality_arrival_revocations,hospitality_arrival_runs FROM cf_business_runtime;

REVOKE UPDATE,DELETE,TRUNCATE ON room_reconciliation_reports FROM cf_business_runtime;

-- Bounded physical access and retained provider/manual evidence.
REVOKE UPDATE,DELETE,TRUNCATE ON hospitality_access_configurations,hospitality_access_observations FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON access_grant_references,hospitality_access_jobs FROM cf_business_runtime;

-- Folio payer agreements, allocations and releases are append-only evidence.
REVOKE UPDATE,DELETE,TRUNCATE ON folio_collection_agreements,folio_collection_allocations,folio_collection_cancellations FROM cf_business_runtime;

-- Section 11 recovery and loyalty: append-only ledgers and decisions.
REVOKE UPDATE,DELETE,TRUNCATE ON service_recovery_actions,loyalty_programs,loyalty_rules,loyalty_rewards,loyalty_transactions,loyalty_redemptions,loyalty_reversals FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON service_recovery_cases,service_recovery_compensation_refs,loyalty_accounts,loyalty_entitlements FROM cf_business_runtime;

-- Section 11 privacy lifecycle and classification history.
REVOKE UPDATE,DELETE,TRUNCATE ON vip_classifications,guest_segments,guest_segment_memberships FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON privacy_requests,legal_holds,data_retention_jobs FROM cf_business_runtime;

-- Section 11 guest merge lineage and durable notifications.
REVOKE UPDATE,DELETE,TRUNCATE ON guest_merge_references,guest_notification_attempts,waitlist_guest_bindings FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON guest_merges,guest_notification_templates,guest_notification_suppressions,guest_notification_jobs FROM cf_business_runtime;
-- Section 9 quantity fragmentation ledger, slot maps and waitlist automation evidence.
REVOKE UPDATE,DELETE,TRUNCATE ON reservation_quantity_changes,reservation_quantity_change_days,reservation_room_slot_maps,waitlist_automation_policies,waitlist_automation_runs,waitlist_automation_offers FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON inventory_release_signals,waitlist_automation_leases FROM cf_business_runtime;
-- Section 10 in-house amendments: extension, early departure and unit-release history.
REVOKE UPDATE,DELETE,TRUNCATE ON stay_extensions,stay_extension_payers,reservation_unit_releases,reservation_unit_release_days,stay_early_departures FROM cf_business_runtime;

-- Annex D.36 partner webhook delivery: attempt and replay evidence is
-- append-only; deliveries and derived health change only through versioned,
-- fenced transitions and are never deleted.
REVOKE UPDATE,DELETE,TRUNCATE ON partner_webhook_delivery_attempts,partner_webhook_replays FROM cf_business_runtime;
REVOKE DELETE,TRUNCATE ON partner_webhook_deliveries,partner_webhook_health FROM cf_business_runtime;
DO $$ BEGIN
 IF has_table_privilege('cf_business_runtime','partner_webhook_delivery_attempts','UPDATE')
 OR has_table_privilege('cf_business_runtime','partner_webhook_replays','DELETE')
 OR has_table_privilege('cf_business_runtime','partner_webhook_deliveries','DELETE')
 THEN RAISE EXCEPTION 'Partner webhook runtime evidence privileges are excessive';END IF;
END $$;
