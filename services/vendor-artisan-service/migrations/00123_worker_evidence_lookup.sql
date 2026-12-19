-- +goose Up
-- Signed revocations identify a case or scan, not a membership. Keep reverse
-- lookups bounded even when the member has already left the company.
CREATE INDEX artisan_worker_identity_case ON artisan_worker_checks(identity_case);
CREATE INDEX artisan_worker_trade_case ON artisan_worker_checks(trade_case);
CREATE INDEX artisan_worker_identity_media ON artisan_worker_checks(identity_media);
CREATE INDEX artisan_worker_trade_media ON artisan_worker_checks(trade_media);
-- +goose Down
DROP INDEX artisan_worker_trade_media;
DROP INDEX artisan_worker_identity_media;
DROP INDEX artisan_worker_trade_case;
DROP INDEX artisan_worker_identity_case;
