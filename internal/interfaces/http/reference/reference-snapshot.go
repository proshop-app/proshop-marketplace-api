package reference

import (
	"context"
	"log/slog"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func snapshotEntry(ctx context.Context, entry appreference.SnapshotEntryView) snapshotEntryJSON {
	item := snapshotEntryJSON{
		ID:         entry.ID,
		Canonical:  entry.CanonicalName,
		Key:        entry.CanonicalKey,
		Status:     entry.Status,
		MergedInto: entry.MergedInto,
		Aliases:    make([]snapshotAliasJSON, 0, len(entry.Aliases)),
	}
	item.Directions, item.Order, item.Label, item.Meta = entry.Directions, entry.Order, entry.Label, entry.Meta
	if entry.MetadataError != nil {
		httpkit.LoggerFrom(ctx).WarnContext(
			ctx,
			"не удалось прочитать метаданные записи справочника",
			slog.String("entryId", string(entry.ID)),
			slog.Any("error", entry.MetadataError),
		)
	}
	for _, alias := range entry.Aliases {
		item.Aliases = append(item.Aliases, snapshotAliasJSON{Text: alias.Text, Key: alias.Key, Kind: alias.Kind})
	}
	return item
}
