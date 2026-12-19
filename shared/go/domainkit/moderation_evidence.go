package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

type ModerationDocument struct {
	Version int64  `json:"version"`
	Purpose string `json:"purpose"`
	Index   int    `json:"index"`
}

func (d ModerationDocument) Valid() bool {
	return d.Version > 0 && d.Index >= 0 && d.Index < 20 && (d.Purpose == "SAFETY" || d.Purpose == "CERTIFICATION" || d.Purpose == "INSPECTION" && d.Index == 0)
}

type ModerationRead struct {
	ModerationDocument
	Reviewer ids.ID `json:"reviewer_id"`
}

type ModerationLink struct {
	Case    ids.ID `json:"case_id"`
	Receipt ids.ID `json:"receipt_id"`
	ModerationRead
	Link VisitLink `json:"link"`
}
