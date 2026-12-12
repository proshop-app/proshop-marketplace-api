package core

import (
	"database/sql"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// NewTestPools подключает тестовый драйвер к фоновому классу для проверки сбоев транзакции.
func NewTestPools(db *sql.DB) *Pools {
	return &Pools{classes: map[ports.DatabaseClass]*ClassPool{
		ports.DatabaseBackground: {db: db, budget: defaultBudget(Budget{})},
	}}
}
