package participant

import (
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	participantview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/participant/view"
)

type shopHeaderJSON struct {
	ports.ShopHeader
	Subscribers int   `json:"subscribers"`
	Subscribed  *bool `json:"subscribed,omitempty"`
}

type shopPageJSON struct {
	Items  []participantview.ShopCardJSON `json:"items"`
	Total  int                            `json:"total"`
	Limit  int                            `json:"limit"`
	Offset int                            `json:"offset"`
}

type hideCardJSON struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}
