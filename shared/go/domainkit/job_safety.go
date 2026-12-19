package domainkit

import (
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"slices"
)

// SafetyAnswers are categorical and never include location, medical details,
// access codes or contact information. Empty answers request the next question.
type SafetyAnswers struct {
	Danger string `json:"immediate_danger,omitempty"`
	Hazard string `json:"hazard_present,omitempty"`
	Access string `json:"safe_access,omitempty"`
}

type SafetyAdvice struct {
	Step     string `json:"step"`
	Question string `json:"question,omitempty"`
	Guidance string `json:"guidance"`
	Eligible bool   `json:"may_request_assessment"`
}

const EmergencyGuidance = "If anyone is in immediate danger, contact local public emergency services now. Do not wait for a trade appointment."

var repairHazards = map[string]string{
	"PIPE_LEAK":         "Is a burst pipe or leak still causing uncontrolled flooding or threatening electrical equipment?",
	"BLOCKED_DRAIN":     "Is sewage still overflowing or is the work area unsafe to enter?",
	"FLOOD_DRAINAGE":    "Is water rising, moving rapidly or blocking a safe exit?",
	"ELECTRICAL_FAULT":  "Are there exposed live parts, sparks, smoke or signs of electric shock?",
	"POWER_FAILURE":     "Is essential safety equipment affected, or is backup power equipment smoking or emitting fumes?",
	"LOCK_REPAIR":       "Is someone trapped, under threat or requesting forced entry?",
	"FIRE_SYSTEM_FAULT": "Is there smoke, a suspected fire or an active evacuation?",
}

func (a SafetyAnswers) Advice(incident string) (SafetyAdvice, error) {
	out := SafetyAdvice{Guidance: EmergencyGuidance}
	for _, answer := range []string{a.Danger, a.Hazard, a.Access} {
		if !slices.Contains([]string{"", "YES", "NO", "UNKNOWN"}, answer) {
			return SafetyAdvice{}, apperrors.InvalidRequest("Choose YES, NO or UNKNOWN for each safety question.")
		}
	}
	hazard := repairHazards[incident]
	switch {
	case incident == "ACTIVE_FIRE" || incident == "SECURITY_THREAT" || incident == "TRAPPED_PERSON" || a.Danger == "YES":
		out.Step = "PUBLIC_EMERGENCY"
		out.Guidance = "Contact local public emergency services immediately. This request cannot send emergency responders."
	case hazard == "":
		return SafetyAdvice{}, apperrors.InvalidRequest("Choose the type of urgent repair.")
	case a.Danger == "UNKNOWN" || a.Hazard == "UNKNOWN" || a.Hazard == "YES" || a.Access == "NO" || a.Access == "UNKNOWN":
		out.Step = "HOLD"
		out.Guidance += " Do not request a visit until the hazard is resolved and access is safe."
	case a.Danger == "":
		out.Step = "CHECK_DANGER"
		out.Question = "Is anyone in immediate danger?"
	case a.Hazard == "":
		out.Step = "CHECK_HAZARD"
		out.Question = hazard
	case a.Access == "":
		out.Step = "CHECK_ACCESS"
		out.Question = "Can an authorized repair worker safely access the site?"
	default:
		out.Step = "TRADE_ASSESSMENT"
		out.Eligible = true
	}
	return out, nil
}

// ValidateSafety preserves the original safe_for_visit declaration. When a
// guided check is supplied, all answers must independently permit assessment.
func (u *UrgentRepair) ValidateSafety() error {
	if u == nil || u.Safety == nil {
		return nil
	}
	result, err := u.Safety.Advice(u.Incident)
	if err != nil {
		return err
	}
	if !result.Eligible || !u.Safe {
		return apperrors.InvalidRequest(result.Guidance)
	}
	return nil
}
