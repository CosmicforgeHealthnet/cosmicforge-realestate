package cfmeet

import (
	shared "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/cfmeet"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Keep Business Operations' existing API and namespace while sharing the
// pinned transport with other domain adapters.
const ContractVersion = shared.ContractVersion
const Namespace = shared.Namespace

type Config = shared.Config
type Principals = shared.Principals
type Client = shared.Client
type StatusError = shared.StatusError

func NewClient(cfg Config) (*Client, error) { cfg.Namespace = Namespace; return shared.NewClient(cfg) }
func Reference(id ids.ID) string            { return shared.Reference(id) }
