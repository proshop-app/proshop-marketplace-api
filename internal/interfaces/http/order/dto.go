package order

import (
	"encoding/json"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
)

type checkoutListJSON struct {
	Items  []json.RawMessage       `json:"items"`
	Next   string                  `json:"next"`
	Issues []appcheckout.ReadIssue `json:"issues,omitempty"`
}
