-- Smaller and marked copies of pictures. A copy is made when somebody asks
-- for it. The original never changes and its checksum stays the evidence.

-- +goose Up
CREATE TABLE media_copies (
 storage_key text PRIMARY KEY,
 media_id uuid NOT NULL REFERENCES media_objects(media_id),
 size text NOT NULL CHECK (size IN ('THUMBNAIL','SMALL','LARGE')),
 marked boolean NOT NULL,
 expires_at timestamptz,
 created_at timestamptz NOT NULL,
 CHECK (marked = (expires_at IS NOT NULL))
);
CREATE INDEX media_copies_media ON media_copies (media_id);
CREATE INDEX media_copies_expiry ON media_copies (expires_at) WHERE expires_at IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM media_copies) THEN
  RAISE EXCEPTION 'copies of pictures are still in storage';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE media_copies;
