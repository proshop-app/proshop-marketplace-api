// Package consoleapi — клиент служебного API консоли: лицевой счёт владельца магазина,
// с которого оплачивается реклама. Суммы — целые копейки.
package consoleapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/httpclient"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

const (
	holdsPath   = "/api/v1/internal/balance/holds"
	headerToken = "x-internal-token"

	codeInsufficient = "BALANCE_INSUFFICIENT"
	codeShopUnknown  = "BALANCE_SHOP_UNKNOWN"

	// Заявки отправляют люди, поэтому одновременных вызовов единицы.
	conns         = 8
	timeout       = 5 * time.Second
	responseLimit = 64 << 10
)

// ErrUnavailable — консоль не ответила или отказала без понятной причины; вызов повторяется.
var ErrUnavailable = errs.New(errs.Unavailable, "console.unavailable", "консоль с лицевым счётом недоступна")

// Config — адрес консоли и токен маркетплейса.
type Config struct {
	BaseURL string
	Token   string
}

// Client выполняет команды над заморозками лицевого счёта.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

type holdJSON struct {
	Reference   ids.UUID     `json:"reference"`
	TenantID    ids.TenantID `json:"tenantId"`
	Amount      int64        `json:"amount"`
	Description string       `json:"description"`
	EndsOn      string       `json:"endsOn"`
	WeekPrice   int64        `json:"weekPrice"`
}

type refundJSON struct {
	Amount int64 `json:"amount"`
}

type refusalJSON struct {
	Code string `json:"code"`
	Data struct {
		Missing int64 `json:"missing"`
	} `json:"data"`
}

// New собирает клиент со своим пределом соединений и сроком вызова.
func New(cfg Config) *Client {
	return &Client{
		baseURL: strings.TrimRight(cfg.BaseURL, "/"),
		token:   cfg.Token,
		http:    httpclient.Internal(httpclient.Config{Conns: conns, Timeout: timeout}),
	}
}

// Hold замораживает деньги под заявку.
func (c *Client) Hold(ctx context.Context, hold ports.AdHold) error {
	return c.post(ctx, holdsPath, holdJSON{
		Reference:   hold.Reference,
		TenantID:    hold.TenantID,
		Amount:      hold.Amount.Kopecks(),
		Description: hold.Description,
		EndsOn:      hold.EndsOn,
		WeekPrice:   hold.WeekPrice.Kopecks(),
	})
}

// Capture списывает замороженное.
func (c *Client) Capture(ctx context.Context, reference ids.UUID) error {
	return c.post(ctx, holdPath(reference, "capture"), struct{}{})
}

// Release снимает заморозку.
func (c *Client) Release(ctx context.Context, reference ids.UUID) error {
	return c.post(ctx, holdPath(reference, "release"), struct{}{})
}

// Refund возвращает на счёт часть списанного.
func (c *Client) Refund(ctx context.Context, reference ids.UUID, total money.Money) error {
	return c.post(ctx, holdPath(reference, "refund"), refundJSON{Amount: total.Kopecks()})
}

func holdPath(reference ids.UUID, action string) string {
	return holdsPath + "/" + url.PathEscape(string(reference)) + "/" + action
}

func (c *Client) post(ctx context.Context, path string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return ErrUnavailable.Wrap(err)
	}
	request.Header.Set(headerToken, c.token)
	request.Header.Set("Content-Type", "application/json")
	reply, err := c.http.Do(request)
	if err != nil {
		return ErrUnavailable.Wrap(err)
	}
	defer func() { _ = reply.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(reply.Body, responseLimit))
	if err != nil {
		return ErrUnavailable.Wrap(err)
	}
	if reply.StatusCode == http.StatusOK {
		return nil
	}
	return refusal(path, reply.StatusCode, raw)
}

func refusal(path string, status int, raw []byte) error {
	var body refusalJSON
	if json.Unmarshal(raw, &body) != nil {
		body = refusalJSON{}
	}
	switch body.Code {
	case codeInsufficient:
		return &promotion.FundsError{Missing: money.FromKopecks(body.Data.Missing)}
	case codeShopUnknown:
		return promotion.ErrAccountMissing
	default:
		return ErrUnavailable.WithMessage(fmt.Sprintf("POST %s: HTTP %d %s", path, status, body.Code))
	}
}
