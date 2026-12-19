package usecases

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

type onboardingCategory struct {
	Role       string   `json:"role"`
	Key        string   `json:"key"`
	Department string   `json:"department_key"`
	Label      string   `json:"label"`
	Modes      []string `json:"candidate_modes"`
	Schemas    []int    `json:"schema_versions"`
}

// Candidate modes describe the seed only. They neither grant permissions
// nor replace the Admin policy and exact leaf checks at publication.
var onboardingCategories = sync.OnceValues(func() (map[string]*onboardingCategory, error) {
	seed, err := catalogue.Open()
	if err != nil {
		return nil, err
	}
	choices := map[string]*onboardingCategory{}
	for _, node := range seed.Nodes {
		if node.Level == "CATEGORY" {
			choices[node.Key] = &onboardingCategory{Role: node.Role, Key: node.Key, Label: node.Name, Department: node.Key[:strings.LastIndexByte(node.Key, '/')]}
		}
	}
	for _, node := range seed.Nodes {
		if node.Level != "PRODUCT_TYPE" && node.Level != "SERVICE_TYPE" {
			continue
		}
		group := node.Key[:strings.LastIndexByte(node.Key, '/')]
		option := choices[group[:strings.LastIndexByte(group, '/')]]
		var policy struct {
			Modes []string `json:"candidate_listing_modes"`
		}
		if err := json.Unmarshal(node.PublicationPolicy, &policy); err != nil {
			return nil, err
		}
		for _, mode := range policy.Modes {
			if !slices.Contains(option.Modes, mode) {
				option.Modes = append(option.Modes, mode)
			}
		}
		if !slices.Contains(option.Schemas, node.SchemaVersion) {
			option.Schemas = append(option.Schemas, node.SchemaVersion)
		}
	}
	return choices, nil
})

var availabilityChoices = []string{"WEEKDAYS", "WEEKENDS", "EVENINGS", "ON_CALL", "BY_APPOINTMENT"}

func (d draftRoleDetails) validatePreferences(role string) error {
	options, err := onboardingCategories()
	if err != nil {
		return err
	}
	for i, mode := range d.Modes {
		if slices.Contains(d.Modes[:i], mode) || !slices.ContainsFunc(d.Categories, func(key string) bool {
			option := options[key]
			return option != nil && option.Role == role && slices.Contains(option.Modes, mode)
		}) {
			return apperrors.InvalidRequest("Choose distinct candidate modes for the selected categories.")
		}
	}
	for i, value := range d.Availability {
		if role != Role || !slices.Contains(availabilityChoices, value) || slices.Contains(d.Availability[:i], value) {
			return apperrors.InvalidRequest("Choose distinct Artisan availability preferences.")
		}
	}
	return nil
}
