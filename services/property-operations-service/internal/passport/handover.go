package passport

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Handover moves the record of a purchased place to the buyer. The legal
// decision was taken on the claim; the origins only carry it out.
type Handover struct {
	Sale     ids.ID
	Property ids.ID
	Unit     *ids.ID
	// Account is the buyer's own account at the receiving origin, and
	// Organisation the company it receives for.
	Account, Organisation ids.ID
	Reviewer              ids.ID
	Joint                 bool
	Parties               []HandoverParty
	Evidence              []ids.ID
	At                    time.Time
}

// HandoverParty is one buyer. Only the claiming one has an account.
type HandoverParty struct {
	ID       ids.ID
	Name     string
	ShareBps int32
	Claiming bool
}

// Asset is what the seller's record says about the place. It carries facts,
// never the seller's people, prices, tenants or files.
type Asset struct {
	Category, Type, Title         string
	Line1, City, State, Country   string
	Area                          string
	Latitude, Longitude           *float64
	Bedrooms, Bathrooms, FloorSqm *int32
	YearBuilt                     *int32
	Parcels                       []AssetParcel
	Unit                          bool
}

// AssetParcel is a piece of land by its official reference.
type AssetParcel struct {
	Reference string
	AreaSqm   *int32
}
