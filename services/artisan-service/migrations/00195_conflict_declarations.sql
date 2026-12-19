-- +goose Up
-- A disclosure is an immutable observation by a party to the actual bid,
-- service request or project. An independence statement cannot erase it.
CREATE TABLE provider_conflict_declarations (
 id uuid PRIMARY KEY,
 resource_kind text NOT NULL CHECK(resource_kind IN ('PURCHASE_BID','PROJECT_OFFER','SERVICE_REQUEST','PROJECT_REQUEST')),
 resource_id uuid NOT NULL,
 resource_version bigint NOT NULL CHECK(resource_version>0),
 project_request uuid REFERENCES project_supply_requests(id),
 actor_domain text NOT NULL CHECK(actor_domain IN ('artisan','professional-services')),
 actor_id uuid NOT NULL,
 party text NOT NULL CHECK(party IN ('SUPPLIER','PURCHASER','PURCHASING_AGENT','ARTISAN','CONTRACTOR','INSPECTOR')),
 relationship text NOT NULL CHECK(relationship IN ('NONE','FAMILY','FINANCIAL','EMPLOYMENT','OWNERSHIP','OTHER')),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((party IN ('CONTRACTOR','INSPECTOR'))=(actor_domain='professional-services')),
 CHECK(project_request IS NOT NULL OR resource_kind NOT IN ('PROJECT_OFFER','PROJECT_REQUEST')),
 UNIQUE(resource_kind,resource_id,resource_version,actor_domain,actor_id,relationship)
);
CREATE INDEX provider_conflicts_by_actor ON provider_conflict_declarations(actor_domain,actor_id,id DESC);
CREATE INDEX provider_conflicts_holds ON provider_conflict_declarations(resource_kind,resource_id) WHERE relationship<>'NONE';
CREATE TRIGGER provider_conflicts_guard BEFORE UPDATE OR DELETE ON provider_conflict_declarations
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_conflict_declarations) THEN RAISE EXCEPTION 'retain conflict disclosure evidence'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_conflict_declarations;
