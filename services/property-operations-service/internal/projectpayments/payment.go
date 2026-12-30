package projectpayments

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/projectcharge"

// The calls to Payment are shared with Marketplace, which makes them for its
// customers. The origins keep using them under these names.
type (
	Checkout          = projectcharge.Checkout
	Receipt           = projectcharge.Receipt
	Allocation        = projectcharge.Allocation
	AllocationLine    = projectcharge.AllocationLine
	ExternalReference = projectcharge.ExternalReference
	ReleaseProof      = projectcharge.ReleaseProof
	RefundStatus      = projectcharge.RefundStatus
)

var (
	Changed        = projectcharge.Changed
	Unavailable    = projectcharge.Unavailable
	Start          = projectcharge.Start
	ReadReceipt    = projectcharge.ReadReceipt
	Allocate       = projectcharge.Allocate
	RecordExternal = projectcharge.RecordExternal
	Release        = projectcharge.Release
	Refund         = projectcharge.Refund
)
