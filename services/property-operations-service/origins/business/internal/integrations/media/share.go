package media

import (
	"context"
	"net/http"
	"net/url"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Sharer lets another service read a file of the company.
type Sharer interface {
	Share(context.Context, Metadata, platform.Service) error
}

// Share keeps the classification of the file: everybody else stays out.
func (c *Client) Share(ctx context.Context, m Metadata, reader platform.Service) error {
	return c.http.Do(ctx, httpx.Request{Method: http.MethodPut, Path: "/internal/v1/media/" + url.PathEscape(m.ID.String()) + "/access-policy",
		Body:           map[string]any{"access_classification": m.Classification, "grants": []map[string]any{{"grantee_type": "SERVICE", "service": string(reader)}}},
		IdempotencyKey: "share:" + m.ID.String() + ":" + string(reader)}, nil)
}
