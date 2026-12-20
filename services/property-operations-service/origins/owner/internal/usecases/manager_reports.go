package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/schema"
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

// ManagerReportDocument returns a short-lived download URL of a submitted
// report's rendered PDF on the owner's property.
func (s *Service) ManagerReportDocument(ctx context.Context, subj authz.Subject, propertyID, reportID ids.ID) (PMView, error) {
	if _, err := s.GetManagerReport(ctx, subj, propertyID, reportID); err != nil {
		return nil, err
	}
	m, err := s.managers()
	if err != nil {
		return nil, err
	}
	raw, err := m.ReportDocument(ctx, reportID)
	if err != nil {
		return nil, pmError(err)
	}
	return view(raw), nil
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

// ManagerRatingInput is the owner's verified rating of an assignment's manager.
type ManagerRatingInput struct {
	Score   int    `json:"score" v:"required,min=1,max=5"`
	Comment string `json:"comment,omitempty" v:"max=2000"`
}

// ManagerComplaintInput is the owner's complaint about an assignment's
// manager; admin-service decides it.
type ManagerComplaintInput struct {
	Category    string `json:"category" v:"required,enum=SERVICE_QUALITY|CONDUCT|FINANCIAL|SAFETY|DATA_PRIVACY|OTHER"`
	Description string `json:"description" v:"required,min=10,max=4000"`
}

// RateManager records the owner's rating of the manager of one of its
// assignments (one per relationship; property-manager-service keeps it).
func (s *Service) RateManager(ctx context.Context, subj authz.Subject, assignment ids.ID, in ManagerRatingInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	return s.managerTrust(ctx, subj, assignment, "ratings", map[string]any{"assignment_id": assignment, "score": in.Score, "comment": in.Comment}, key)
}

// ComplainAboutManager files the owner's complaint about the manager of one
// of its assignments.
func (s *Service) ComplainAboutManager(ctx context.Context, subj authz.Subject, assignment ids.ID, in ManagerComplaintInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	return s.managerTrust(ctx, subj, assignment, "complaints", map[string]any{"assignment_id": assignment, "category": in.Category, "description": in.Description}, key)
}

func (s *Service) managerTrust(ctx context.Context, subj authz.Subject, assignment ids.ID, kind string, body map[string]any, key string) (PMView, error) {
	var property ids.ID
	var status string
	if err := s.Pool.QueryRow(ctx, `SELECT property_id,status FROM manager_assignments WHERE id=$1`, assignment).Scan(&property, &status); err != nil {
		if isNoRows(err) {
			return nil, notFound("manager_assignment")
		}
		return nil, err
	}
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapManagerAssign), property); err != nil {
		if apperrors.CodeOf(err) == "PROPERTY_NOT_FOUND" {
			return nil, notFound("manager_assignment")
		}
		return nil, err
	}
	if status == "PROPOSED" {
		return nil, precondition("NO_VERIFIED_RELATIONSHIP", "The manager never accepted this assignment.")
	}
	m, err := s.managers()
	if err != nil {
		return nil, err
	}
	raw, err := m.Trust(ownerActor(ctx, accountOf(subj)), kind, body, key)
	if err != nil {
		return nil, pmError(err)
	}
	if err := s.InTx(ctx, func(ctx context.Context) error {
		return s.record(ctx, "manager."+kind+".submitted", AggAssignment, assignment, nil, nil)
	}); err != nil {
		s.Logger.WarnContext(ctx, "manager trust audit not recorded", "error", err)
	}
	return view(raw), nil
}
