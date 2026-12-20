CREATE SCHEMA po_import;
REVOKE ALL ON SCHEMA po_import FROM PUBLIC;
CREATE TABLE po_import.source (
    origin text PRIMARY KEY CHECK (origin IN ('OWNER','BUSINESS')),
    manifest text NOT NULL,
    audit_id uuid NOT NULL UNIQUE DEFAULT uuidv7(),
    phase text NOT NULL CHECK (phase IN ('LOADING','SEALED'))
);
CREATE TABLE po_import.batches (
    origin text NOT NULL REFERENCES po_import.source(origin),
    batch integer NOT NULL,
    content text NOT NULL,
    row_count bigint NOT NULL CHECK (row_count >= 0),
    PRIMARY KEY (origin,batch)
);
-- Failed batches remain wholly in the pinned source. The error ledger contains
-- no source values, only a locator for review against the immutable snapshot.
CREATE TABLE po_import.failures (
    origin text NOT NULL REFERENCES po_import.source(origin),
    batch integer NOT NULL,
    sql_state text NOT NULL,
    resolved boolean NOT NULL DEFAULT false
);
