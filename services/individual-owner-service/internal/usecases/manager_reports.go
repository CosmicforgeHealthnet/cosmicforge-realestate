package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/schema"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Manager reports reach the owner through the owner app: the owner is
// authorized on the property here, then property-manager-service returns
// only the reports submitted to this owner (it checks the source party).

// ReportCommentInput is an owner comment, acknowledgement or escalation.
type ReportCommentInput struct {
	Kind string `json:"kind" v:"required,enum=COMMENT|ACKNOWLEDGEMENT|ESCALATION"`
	Body string `json:"body" v:"required,max=4000"`
}

// ListManagerReports lists the submitted manager reports on a property.
func (s *Service) ListManagerReports(ctx context.Context, subj authz.Subject, propertyID ids.ID) (PMView, error) {
	if _, err := s.authorize(ctx, subj, authz.Read(authz.CapManagerAssign), propertyID); err != nil {
		return nil, err
	}
	m, err := s.managers()
	if err != nil {
		return nil, err
	}
	raw, err := m.ListReports(ctx, propertyID)
	if err != nil {
		return nil, pmError(err)
	}
	return view(raw), nil
}

// GetManagerReport returns one submitted report (the owner must hold the
// property; PM returns it only to the party it was submitted to).
func (s *Service) GetManagerReport(ctx context.Context, subj authz.Subject, propertyID, reportID ids.ID) (PMView, error) {
	if _, err := s.authorize(ctx, subj, authz.Read(authz.CapManagerAssign), propertyID); err != nil {
		return nil, err
	}
	m, err := s.managers()
	if err != nil {
		return nil, err
	}
	raw, err := m.GetReport(ctx, reportID)
	if err != nil {
		return nil, pmError(err)
	}
	v := view(raw)
	if pid, _ := v["property_id"].(string); pid != propertyID.String() {
		return nil, apperrors.NotFound("REPORT_NOT_FOUND", "Report not found on this property.")
	}
	return v, nil
}

// CommentManagerReport relays the owner's comment, acknowledgement or
// escalation to property-manager-service.
func (s *Service) CommentManagerReport(ctx context.Context, subj authz.Subject, propertyID, reportID ids.ID, in ReportCommentInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	if _, err := s.authorize(ctx, subj, authz.Read(authz.CapManagerAssign), propertyID); err != nil {
		return nil, err
	}
	m, err := s.managers()
	if err != nil {
		return nil, err
	}
	raw, err := m.CommentReport(ctx, reportID, map[string]any{"kind": in.Kind, "body": in.Body}, key)
	if err != nil {
		return nil, pmError(err)
	}
	return view(raw), nil
}
