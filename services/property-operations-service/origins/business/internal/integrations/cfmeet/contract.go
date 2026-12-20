// Package cfmeet adapts Business Operations to the pinned Messaging API.
package cfmeet

import shared "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/cfmeet"

var ErrContractUnavailable = shared.ErrContractUnavailable
var ErrRejected = shared.ErrRejected
var ErrPrincipalUnmapped = shared.ErrPrincipalUnmapped

type API = shared.API
type Unavailable = shared.Unavailable
type CFMeetContextRequest = shared.CFMeetContextRequest
type CFMeetContext = shared.CFMeetContext
