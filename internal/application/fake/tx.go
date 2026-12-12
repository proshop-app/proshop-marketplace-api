package fake

import (
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports/transaction"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

type tx struct {
	hooks transaction.CommitHooks
	data  *data
}

func (t *tx) Participants() participant.Repository { return participants{t.data} }

func (t *tx) TenantPurge() ports.TenantPurge { return tenantPurge{t.data} }

func (t *tx) Registry() participant.Registry { return registry{t.data} }

func (t *tx) Products() catalog.ProductRepository { return products{t.data} }

func (t *tx) Signals() catalog.SignalsRepository { return signals{t.data} }

func (t *tx) StoreCards() ports.StoreCards { return storeCards{t.data} }

func (t *tx) Offers() ports.OfferStates { return offers{t.data} }

func (t *tx) Outbox() ports.Outbox { return outbox{t.data} }

func (t *tx) Inbox() ports.Inbox { return inbox{t.data} }

func (t *tx) Parked() ports.ParkedEvents { return parked{t.data} }

func (t *tx) Buyers() buyer.Repository { return buyers{t.data} }

func (t *tx) Challenges() buyer.ChallengeRepository { return challenges{t.data} }

func (t *tx) Carts() cart.Repository { return carts{t.data} }

func (t *tx) Returns() ports.ReturnStore { return returnStore{data: t.data} }

func (t *tx) Checkouts() checkout.Repository { return checkouts{t.data} }

func (t *tx) Taxonomy() taxonomy.Repository { return taxonomies{t.data} }

func (t *tx) AfterCommit(fn func()) { t.hooks.AfterCommit(fn) }

func (t *tx) Promotion() promotion.Repository {
	return promotionRepo{d: t.data.promotion, participants: t.data.participants}
}

func (t *tx) Revalidation() ports.RevalidationStore { return revalidations{t.data} }
