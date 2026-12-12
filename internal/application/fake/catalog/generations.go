package catalog

import (
	"context"
	"fmt"
	"sync"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// Generations хранит набор документов для каждого поколения и указатель на рабочее.
type Generations struct {
	mu          sync.Mutex
	generations map[string]map[string]ports.OfferDocument
	active      string
	counter     int
}

// Exists — рабочее поколение заведено.
func (x *Generations) Exists(context.Context) (bool, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	return x.active != "", nil
}

// NewGeneration заводит пустое поколение.
func (x *Generations) NewGeneration(context.Context) (string, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	return x.newGeneration(), nil
}

// Activate делает поколение рабочим и удаляет прежние.
func (x *Generations) Activate(_ context.Context, generation string) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	if _, ok := x.generations[generation]; !ok {
		return fmt.Errorf("нет поколения %s", generation)
	}

	for name := range x.generations {
		if name != generation {
			delete(x.generations, name)
		}
	}

	x.active = generation

	return nil
}

// Active — имя рабочего поколения.
func (x *Generations) Active() string {
	x.mu.Lock()
	defer x.mu.Unlock()

	return x.active
}

// NeedsRebuild не требует фонового переноса у индекса в памяти.
func (x *Generations) NeedsRebuild(context.Context) (bool, error) {
	return false, nil
}

// Read передаёт рабочее поколение на время чтения под общей блокировкой.
func Read(x *Generations, read func(map[string]ports.OfferDocument)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	read(x.generations[x.active])
}

// EnsureActive выполняет проверку фикстуры и при необходимости создаёт рабочее поколение.
func EnsureActive(x *Generations, check func() error) (string, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := check(); err != nil {
		return "", err
	}
	if x.active == "" {
		x.active = x.newGeneration()
	}
	return x.active, nil
}

// Write записывает документы с учётом их версий, если проверка фикстуры прошла.
func Write(
	x *Generations,
	generation string,
	docs []ports.OfferDocument,
	check func() error,
) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	if err := check(); err != nil {
		return err
	}
	target, ok := x.generations[generation]
	if !ok {
		return fmt.Errorf("нет поколения %s", generation)
	}
	for _, doc := range docs {
		if stored, ok := target[doc.ID]; ok && stored.Version > doc.Version {
			continue
		}
		target[doc.ID] = doc
	}
	return nil
}

func (x *Generations) newGeneration() string {
	if x.generations == nil {
		x.generations = make(map[string]map[string]ports.OfferDocument)
	}
	x.counter++
	name := fmt.Sprintf("gen-%d", x.counter)
	x.generations[name] = map[string]ports.OfferDocument{}
	return name
}
