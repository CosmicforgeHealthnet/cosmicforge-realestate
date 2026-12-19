// Package catalogue provides the Vendor & Artisan draft taxonomy input.
package catalogue

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

//go:embed provider-taxonomy-1.1.0.json
var input []byte

//go:embed provider-taxonomy-1.1.0.sha256
var checksum string

type Node struct {
	ID                ids.ID          `json:"id"`
	Key               string          `json:"key"`
	Role              string          `json:"role"`
	Level             string          `json:"level"`
	Name              string          `json:"name"`
	ParentID          *ids.ID         `json:"parent_id"`
	CanonicalID       *ids.ID         `json:"canonical_id"`
	SchemaVersion     int             `json:"schema_version"`
	AttributeTemplate string          `json:"attribute_template"`
	Attributes        json.RawMessage `json:"attributes"`
	PublicationPolicy json.RawMessage `json:"publication_policy"`
}

type Seed struct {
	Version string         `json:"version"`
	Nodes   []Node         `json:"nodes"`
	Units   []string       `json:"unit_codes"`
	Counts  map[string]int `json:"counts"`
	SHA256  string         `json:"sha256"`
	byKey   map[string]Node
}

// Open verifies the pinned input and validates the taxonomy relationships.
// The returned seed is shared and callers must treat it as read-only.
var Open = sync.OnceValues(func() (*Seed, error) {
	fields := strings.Fields(checksum)
	hash := sha256.Sum256(input)
	if len(fields) != 2 || fields[0] != hex.EncodeToString(hash[:]) {
		return nil, fmt.Errorf("catalogue: embedded seed checksum mismatch")
	}
	var seed Seed
	if err := json.Unmarshal(input, &seed); err != nil {
		return nil, fmt.Errorf("catalogue: decode seed: %w", err)
	}
	if err := seed.validate(); err != nil {
		return nil, err
	}
	seed.SHA256 = fields[0]
	return &seed, nil
})

func (s *Seed) validate() error {
	if s.Version == "" || len(s.Nodes) == 0 || len(s.Units) == 0 {
		return fmt.Errorf("catalogue: incomplete seed")
	}
	parents := map[string]string{"CATEGORY": "DEPARTMENT", "SUBCATEGORY": "CATEGORY", "PRODUCT_TYPE": "SUBCATEGORY", "SERVICE_TYPE": "SUBCATEGORY", "CROSS_LINK": "SUBCATEGORY"}
	groups := map[string]string{"DEPARTMENT": "departments", "CATEGORY": "categories", "SUBCATEGORY": "subcategories", "PRODUCT_TYPE": "types", "SERVICE_TYPE": "types", "CROSS_LINK": "cross_links"}
	idsByNode := make(map[ids.ID]Node, len(s.Nodes))
	s.byKey = make(map[string]Node, len(s.Nodes))
	counts := make(map[string]int)
	for _, node := range s.Nodes {
		if node.ID.Version() != 5 || node.Name == "" || groups[node.Level] == "" || node.Role != "VENDOR" && node.Role != "ARTISAN" ||
			!strings.HasPrefix(node.Key, strings.ToLower(node.Role)+"/") {
			return fmt.Errorf("catalogue: invalid node %q", node.Key)
		}
		if _, ok := idsByNode[node.ID]; ok {
			return fmt.Errorf("catalogue: duplicate ID for %q", node.Key)
		}
		if _, ok := s.byKey[node.Key]; ok {
			return fmt.Errorf("catalogue: duplicate key %q", node.Key)
		}
		idsByNode[node.ID], s.byKey[node.Key] = node, node
		counts[node.Role+"_"+groups[node.Level]]++
	}
	if len(counts) != len(s.Counts) {
		return fmt.Errorf("catalogue: incomplete count manifest")
	}
	for group, count := range counts {
		if s.Counts[group] != count {
			return fmt.Errorf("catalogue: wrong count for %s", group)
		}
	}
	for _, node := range s.Nodes {
		if node.Level == "DEPARTMENT" {
			if node.ParentID != nil {
				return fmt.Errorf("catalogue: department %q has a parent", node.Key)
			}
		} else {
			if node.ParentID == nil {
				return fmt.Errorf("catalogue: missing parent for %q", node.Key)
			}
			parent := idsByNode[*node.ParentID]
			parentKey := node.Key[:strings.LastIndexByte(node.Key, '/')]
			if parent.Role != node.Role || parent.Level != parents[node.Level] || parent.Key != parentKey {
				return fmt.Errorf("catalogue: invalid parent for %q", node.Key)
			}
		}
		canonicalLevel := "SERVICE_TYPE"
		if node.Role == "VENDOR" {
			canonicalLevel = "PRODUCT_TYPE"
		}
		switch node.Level {
		case "CROSS_LINK":
			if node.CanonicalID == nil || idsByNode[*node.CanonicalID].Level != canonicalLevel || idsByNode[*node.CanonicalID].Role != node.Role {
				return fmt.Errorf("catalogue: invalid cross-link %q", node.Key)
			}
		case "PRODUCT_TYPE", "SERVICE_TYPE":
			if node.Level != canonicalLevel || node.CanonicalID != nil || node.SchemaVersion < 1 {
				return fmt.Errorf("catalogue: invalid canonical leaf %q", node.Key)
			}
			if err := validateLeaf(node); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateLeaf(node Node) error {
	var fields []Attribute
	if err := json.Unmarshal(node.Attributes, &fields); err != nil || len(fields) == 0 {
		return fmt.Errorf("catalogue: missing attribute schema for %q", node.Key)
	}
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		if field.Key == "" || seen[field.Key] {
			return fmt.Errorf("catalogue: duplicate or empty attribute in %q", node.Key)
		}
		seen[field.Key] = true
		switch field.Type {
		case "enum", "enum_set":
			for i, option := range field.Options {
				if strings.TrimSpace(option) == "" || slices.Contains(field.Options[:i], option) {
					return fmt.Errorf("catalogue: duplicate or empty enum value in %q", node.Key)
				}
			}
			if len(field.Options) == 0 {
				return fmt.Errorf("catalogue: enum has no options in %q", node.Key)
			}
		case "string", "boolean", "integer", "decimal", "date", "media_ref_array":
		default:
			return fmt.Errorf("catalogue: unsupported attribute type %q in %q", field.Type, node.Key)
		}
	}
	var policy struct {
		State                string   `json:"state"`
		AllowPaidPublication *bool    `json:"allow_paid_publication"`
		Risk                 string   `json:"risk"`
		Modes                []string `json:"candidate_listing_modes"`
		Condition            *string  `json:"condition_default"`
		Verified             bool     `json:"require_verified_role"`
		Eligible             bool     `json:"require_category_eligibility"`
	}
	if err := json.Unmarshal(node.PublicationPolicy, &policy); err != nil || policy.State != "DRAFT_POLICY_REVIEW" || (policy.Risk != "REVIEW_REQUIRED" && policy.Risk != "STANDARD_REVIEW") || policy.AllowPaidPublication == nil || *policy.AllowPaidPublication || !policy.Verified || !policy.Eligible || len(policy.Modes) == 0 {
		return fmt.Errorf("catalogue: seeded policy can only be a draft for %q", node.Key)
	}
	allowed := []string{"BOOKING", "ASSESSMENT", "QUOTE", "RECURRING", "EMERGENCY", "WORK_PACKAGE"}
	if node.Role == "VENDOR" {
		if policy.Condition == nil || *policy.Condition != "NEW_ONLY_UNTIL_APPROVED" {
			return fmt.Errorf("catalogue: invalid initial condition for %q", node.Key)
		}
		allowed = []string{"READY_STOCK", "WHOLESALE", "PREORDER", "MADE_TO_ORDER", "RFQ", "CONTRACT_SUPPLY", "RENTAL"}
	} else if policy.Condition != nil {
		return fmt.Errorf("catalogue: condition supplied for service %q", node.Key)
	}
	for i, mode := range policy.Modes {
		if !slices.Contains(allowed, mode) || slices.Contains(policy.Modes[:i], mode) {
			return fmt.Errorf("catalogue: invalid listing mode in %q", node.Key)
		}
	}
	return nil
}

// HasCategory checks a draft role application against the agreed taxonomy.
func (s *Seed) HasCategory(role, key string) bool {
	node, ok := s.byKey[key]
	return ok && node.Role == role && node.Level == "CATEGORY"
}
