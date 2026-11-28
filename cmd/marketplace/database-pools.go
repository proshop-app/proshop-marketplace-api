package main

import (
	"fmt"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/config"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/kafka"
)

const (
	// maxProcessConnections — потолок суммы пулов процесса: столько клиентских соединений
	// реплика может держать к базе или пулеру одновременно, не считая сеансов блокировок.
	maxProcessConnections = 1000
)

// databasePools — пул на класс нагрузки; сумма пулов ограничена потолком процесса.
func databasePools(cfg config.Config) (map[ports.DatabaseClass]postgres.PoolConfig, error) {
	db := cfg.Database
	var err error
	// Воркер приёма держит соединение всю транзакцию проекции: меньший пул превратил бы
	// воркеры в очередь за соединением.
	db.Ingestion.MaxConns, err = fitConnections(
		"DATABASE_INGESTION_MAX_CONNS",
		db.Ingestion.MaxConns,
		cfg.Kafka.Workers+kafka.OrderWorkers,
		"KAFKA_WORKERS и воркеров статусов заказов",
	)
	if err != nil {
		return nil, err
	}
	// Каждое место исполнителя держит не больше одного соединения, ещё одно — взятие задач:
	// при таком пуле ни одно место не ждёт соединения за другим.
	db.Orders.MaxConns, err = fitConnections(
		"DATABASE_ORDERS_MAX_CONNS",
		db.Orders.MaxConns,
		appcheckout.ExecutorSlots+1,
		"мест исполнителя оформления и взятия задач",
	)
	if err != nil {
		return nil, err
	}
	classes := map[ports.DatabaseClass]config.DatabasePool{
		ports.DatabaseRead:       db.Read,
		ports.DatabaseCheckout:   db.Checkout,
		ports.DatabaseWrite:      db.Write,
		ports.DatabaseIngestion:  db.Ingestion,
		ports.DatabaseBackground: db.Background,
		ports.DatabaseOrders:     db.Orders,
	}
	pools := make(map[ports.DatabaseClass]postgres.PoolConfig, len(classes))
	var total int32
	for class, pool := range classes {
		total += pool.MaxConns
		pools[class] = postgres.PoolConfig{
			MaxConns: pool.MaxConns,
			Budget:   postgres.Budget(pool.Budget),
			User:     pool.User,
			Password: pool.Password,
		}
	}
	if total > maxProcessConnections {
		return nil, fmt.Errorf("DATABASE_*_MAX_CONNS: сумма пулов %d больше %d", total, maxProcessConnections)
	}

	return pools, nil
}

// fitConnections — пул под одновременных держателей соединений: без переменной он равен
// их числу, меньше — отказ старта.
func fitConnections(name string, configured int32, holders int, who string) (int32, error) {
	if holders > maxProcessConnections {
		return 0, fmt.Errorf("%s: %d держателей соединений больше %d", name, holders, maxProcessConnections)
	}
	if configured == 0 {
		return int32(holders), nil //nolint:gosec // не больше maxProcessConnections
	}
	if int(configured) < holders {
		return 0, fmt.Errorf("%s: не меньше %d — %s", name, holders, who)
	}
	return configured, nil
}
