package postgres

import (
	"time"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

var _ reference.Repository = (*References)(nil)

// References — реестр справочных сущностей в схеме reference.
type References struct {
	db   *gorm.DB
	wake func(string, time.Time)
}

func uuidStrings(list []ids.UUID) []string {
	out := make([]string, 0, len(list))
	for _, id := range list {
		out = append(out, string(id))
	}
	return out
}
