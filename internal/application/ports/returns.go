package ports

import (
	"context"
	"io"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ReturnSubmission закрепляет ключ и состав покупательской подачи.
type ReturnSubmission struct {
	PurchaseID ids.UUID
	Key        ids.UUID
	Digest     []byte
	Groups     []ReturnIntent
}

// ReturnIntent связывает неизменяемые поля заявки с будущим снимком магазина.
type ReturnIntent struct {
	Address returns.Address `json:"address"`
	Details returns.Details `json:"details"`
}

// ReturnStore работает с адресами и записями возвратов в транзакции.
type ReturnStore interface {
	Groups(context.Context, ids.UUID, ids.UUID, []ids.TenantID) ([]returns.Address, error)
	Reserve(context.Context, ReturnSubmission) error
	Apply(context.Context, ids.UUID, returns.Snapshot) error
}

// ReturnReader читает группы покупки и локальную проекцию возвратов.
type ReturnReader interface {
	BuyerGroup(context.Context, ids.UUID, ids.UUID, ids.TenantID) (returns.Address, error)
	BuyerReturns(context.Context, ids.UUID, ids.UUID, returns.Cursor, int) ([]returns.Record, error)
	BuyerReturn(context.Context, ids.UUID, ids.UUID, ids.TenantID, ids.UUID) (returns.Record, error)
	Disputes(context.Context, returns.Cursor, int) ([]returns.Record, error)
	Dispute(context.Context, ids.TenantID, ids.UUID) (returns.Record, error)
}

// CreateReturn — команда подачи заявки одному магазину.
type CreateReturn struct {
	ID      ids.UUID       `json:"id"`
	BuyerID ids.UUID       `json:"buyerId"`
	Items   []returns.Item `json:"items"`
	Reason  string         `json:"reason"`
	returns.Details
}

// ReturnUpload передаёт поток одного фото известного размера.
type ReturnUpload struct {
	Body        io.Reader
	Size        int64
	ContentType string
}

// ReturnPhoto — временное вложение будущей заявки.
type ReturnPhoto struct {
	ID        ids.UUID  `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// ReturnPhotoLink — временный доступ к приватному фото.
type ReturnPhotoLink struct {
	PhotoID   ids.UUID  `json:"photoId"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// ResolveReturn содержит проверенного оператора и его решение.
type ResolveReturn struct {
	OperatorID string `json:"operatorId"`
	Outcome    string `json:"outcome"`
	Comment    string `json:"comment"`
}

// ReturnPickupQuery задаёт одну страницу доступных точек сдачи.
type ReturnPickupQuery struct {
	Carrier string
	City    string
	Search  string
	Limit   int
	Cursor  string
}

// ReturnPickupPage содержит страницу магазина и его непрозрачный курсор.
type ReturnPickupPage struct {
	Items      []returns.PickupPoint `json:"items"`
	NextCursor string                `json:"nextCursor,omitempty"`
}

// SellerReturns — доверенный канал команд и адресных чтений у магазина.
type SellerReturns interface {
	ReturnCarriers(context.Context, returns.Address, ids.UUID) ([]delivery.Carrier, error)
	ReturnPickupPoints(context.Context, returns.Address, ids.UUID, ReturnPickupQuery) (ReturnPickupPage, error)
	CreateReturn(context.Context, returns.Address, CreateReturn) (returns.Record, error)
	UploadReturnPhoto(context.Context, returns.Address, ids.UUID, ReturnUpload) (ReturnPhoto, error)
	ReturnDispute(context.Context, returns.Address, string) (returns.Card, error)
	ReturnPhotoLinks(context.Context, returns.Address, string) ([]ReturnPhotoLink, error)
	BuyerReturnPhotoLinks(context.Context, returns.Address, ids.UUID) ([]ReturnPhotoLink, error)
	ResolveReturn(context.Context, returns.Address, ResolveReturn) (returns.Card, error)
}
