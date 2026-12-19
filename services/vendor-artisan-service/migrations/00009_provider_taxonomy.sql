-- +goose Up
CREATE TABLE provider_taxonomy_seed_imports (
    version        text PRIMARY KEY,
    sha256         text NOT NULL UNIQUE CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    node_count     integer NOT NULL CHECK (node_count > 0),
    imported_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE provider_taxonomy_nodes (
    id                 uuid PRIMARY KEY CHECK (substring(id::text,15,1)='5'),
    key                text NOT NULL UNIQUE,
    role               text NOT NULL CHECK (role IN ('VENDOR','ARTISAN')),
    level              text NOT NULL CHECK (level IN ('DEPARTMENT','CATEGORY','SUBCATEGORY','PRODUCT_TYPE','SERVICE_TYPE','CROSS_LINK')),
    label              text NOT NULL CHECK (length(label)>0),
    attribute_template text,
    parent_id          uuid,
    canonical_id       uuid,
    seed_version       text NOT NULL REFERENCES provider_taxonomy_seed_imports(version),
    parent_level       text GENERATED ALWAYS AS (CASE level WHEN 'CATEGORY' THEN 'DEPARTMENT'
        WHEN 'DEPARTMENT' THEN NULL WHEN 'SUBCATEGORY' THEN 'CATEGORY' ELSE 'SUBCATEGORY' END) STORED,
    canonical_level    text GENERATED ALWAYS AS (CASE role WHEN 'VENDOR' THEN 'PRODUCT_TYPE' ELSE 'SERVICE_TYPE' END) STORED,
    UNIQUE (id,role,level),
    CHECK ((parent_id IS NULL) = (level='DEPARTMENT')),
    CHECK ((canonical_id IS NOT NULL) = (level='CROSS_LINK')),
    CHECK (level <> 'PRODUCT_TYPE' OR role='VENDOR'),
    CHECK (level <> 'SERVICE_TYPE' OR role='ARTISAN'),
    FOREIGN KEY (parent_id,role,parent_level) REFERENCES provider_taxonomy_nodes(id,role,level) DEFERRABLE INITIALLY DEFERRED,
    FOREIGN KEY (canonical_id,role,canonical_level) REFERENCES provider_taxonomy_nodes(id,role,level) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX provider_taxonomy_nodes_parent ON provider_taxonomy_nodes (role,parent_id,key);

CREATE TABLE provider_taxonomy_schema_drafts (
    node_id             uuid    NOT NULL,
    role                text    NOT NULL,
    level               text    NOT NULL CHECK (level IN ('PRODUCT_TYPE','SERVICE_TYPE')),
    version             integer NOT NULL CHECK (version > 0),
    attributes          jsonb   NOT NULL CHECK (jsonb_typeof(attributes)='array' AND jsonb_array_length(attributes)>0),
    publication_policy  jsonb   NOT NULL CHECK (publication_policy @> '{"state":"DRAFT_POLICY_REVIEW","allow_paid_publication":false}'::jsonb),
    PRIMARY KEY (node_id,version),
    FOREIGN KEY (node_id,role,level) REFERENCES provider_taxonomy_nodes(id,role,level)
);

CREATE TABLE provider_taxonomy_seed_units (
    code          text PRIMARY KEY CHECK (code ~ '^[A-Z][A-Z0-9]{0,15}$'),
    seed_version  text NOT NULL REFERENCES provider_taxonomy_seed_imports(version)
);

-- +goose Down
-- These tables only hold the unapproved seed draft. Preserve authored policy
-- and publication history in separate migrations before exposing them.
DROP TABLE provider_taxonomy_seed_units, provider_taxonomy_schema_drafts, provider_taxonomy_nodes, provider_taxonomy_seed_imports;
