-- +goose Up
-- One moderated review has one vote regardless of its dimension count.
-- Appeal decisions in provider_feedback_status apply immediately.
CREATE VIEW provider_listing_ratings AS
SELECT f.role, f.listing_id, count(*) AS review_count, round(avg(scores.mean),2) AS rating
FROM provider_feedback_status f
CROSS JOIN LATERAL (
 SELECT avg(value::numeric) AS mean FROM jsonb_each_text(f.dimensions)
) scores
WHERE f.kind='REVIEW' AND f.effective_decision='KEEP' AND scores.mean IS NOT NULL
GROUP BY f.role,f.listing_id;

-- +goose Down
DROP VIEW provider_listing_ratings;
