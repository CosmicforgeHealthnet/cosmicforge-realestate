package integration

import (
	"encoding/json"
)

func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
