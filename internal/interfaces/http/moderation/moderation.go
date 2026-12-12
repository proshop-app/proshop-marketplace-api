package moderation

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
)

func decisionHistory(history []moderation.Decision) []any {
	result := make([]any, 0, len(history))
	for _, d := range history {
		result = append(result, decisionJSON(&d))
	}
	return result
}

func verdictHistory(history []moderation.VerdictState) []any {
	result := make([]any, 0, len(history))
	for _, v := range history {
		result = append(result, map[string]any{
			"revision":        v.Revision,
			"status":          v.Status,
			"reasons":         v.Reasons,
			"decidedBy":       v.DecidedBy,
			"operator":        v.Operator,
			"rulesRevision":   v.RulesRevision,
			"taxonomyVersion": v.TaxonomyVersion,
			"at":              v.UpdatedAt,
		})
	}
	return result
}
