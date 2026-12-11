package platformapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const returnBasePath = "/api/v1/internal/marketplace-returns/tenants/"

type returnResponse[T any] struct {
	OK   bool `json:"ok"`
	Data *T   `json:"data"`
}

type returnCall struct {
	address     returns.Address
	method      string
	suffix      string
	status      int
	body        io.Reader
	size        int64
	contentType string
}

var returnRefusals = map[string]error{
	"RETURN_NOT_FOUND":                    returns.ErrNotFound,
	"RETURN_ORDER_NOT_RECEIVED":           returns.ErrNotReceived,
	"RETURN_QUANTITY_UNAVAILABLE":         returns.ErrQuantity,
	"RETURN_TRANSITION_CONFLICT":          returns.ErrTransition,
	"RETURN_ID_CONFLICT":                  returns.ErrKeyConflict,
	"RETURN_INVALID_ITEMS":                returns.ErrItems,
	"RETURN_INVALID_PHOTO":                returns.ErrPhoto,
	"RETURN_PHOTO_TOO_LARGE":              returns.ErrPhotoSize,
	"REQUEST_BODY_INVALID":                returns.ErrInput,
	"REQUEST_QUERY_INVALID":               returns.ErrInput,
	"RETURN_SHIPMENT_ROUTE_UNSUPPORTED":   returns.ErrRouteUnsupported,
	"RETURN_SHIPMENT_CARRIER_UNAVAILABLE": returns.ErrCarrierUnavailable,
	"RETURN_PICKUP_POINTS_FAILED":         returns.ErrUnavailable,
	"RETURN_CARRIERS_READ_FAILED":         returns.ErrUnavailable,
}

// ReturnCarriers читает список перевозчиков для заказа у продавца.
func (c *Client) ReturnCarriers(
	ctx context.Context, address returns.Address, buyer ids.UUID,
) ([]delivery.Carrier, error) {
	params := url.Values{"buyerId": {string(buyer)}}
	carriers, err := getReturn[[]delivery.Carrier](ctx, c, address, "/carriers?"+params.Encode())
	if err != nil {
		return nil, err
	}
	for _, carrier := range carriers {
		if !returns.ValidCarrier(carrier) {
			return nil, ErrInvalidResponse
		}
	}
	return carriers, nil
}

// ReturnPickupPoints запрашивает адресную страницу точек сдачи магазина.
func (c *Client) ReturnPickupPoints(
	ctx context.Context, address returns.Address, buyer ids.UUID, query ports.ReturnPickupQuery,
) (ports.ReturnPickupPage, error) {
	params := url.Values{
		"buyerId": {string(buyer)},
		"carrier": {query.Carrier},
		"city":    {query.City},
		"limit":   {strconv.Itoa(query.Limit)},
	}
	if query.Search != "" {
		params.Set("q", query.Search)
	}
	if query.Cursor != "" {
		params.Set("cursor", query.Cursor)
	}
	page, err := getReturn[ports.ReturnPickupPage](ctx, c, address, "/pickup-points?"+params.Encode())
	if err == nil && (page.Items == nil || len(page.Items) > query.Limit) {
		return ports.ReturnPickupPage{}, ErrInvalidResponse
	}
	return page, err
}

// CreateReturn отправляет одну заявку магазину.
func (c *Client) CreateReturn(
	ctx context.Context, address returns.Address, body ports.CreateReturn,
) (returns.Record, error) {
	call := returnCall{
		address: address,
		method:  http.MethodPost,
		status:  http.StatusCreated,
	}
	record, err := postReturn[returns.Record](ctx, c, call, body)
	return checkedReturn(address, record, err)
}

// UploadReturnPhoto передаёт бинарный поток с известным Content-Length.
func (c *Client) UploadReturnPhoto(
	ctx context.Context, address returns.Address, buyer ids.UUID, upload ports.ReturnUpload,
) (ports.ReturnPhoto, error) {
	call := returnCall{
		address:     address,
		method:      http.MethodPost,
		suffix:      returnSuffix(address, "/uploads", "buyerId", string(buyer)),
		status:      http.StatusCreated,
		body:        upload.Body,
		size:        upload.Size,
		contentType: upload.ContentType,
	}
	photo, err := sendReturn[ports.ReturnPhoto](ctx, c, call)
	if err == nil {
		if _, parseErr := ids.ParseUUID(string(photo.ID)); parseErr != nil || photo.ExpiresAt.IsZero() {
			return ports.ReturnPhoto{}, ErrInvalidResponse
		}
	}
	return photo, err
}

// ReturnDispute читает адресную карточку с журналом.
func (c *Client) ReturnDispute(
	ctx context.Context, address returns.Address, operator string,
) (returns.Card, error) {
	card, err := getReturn[returns.Card](ctx, c, address, returnSuffix(address, "", "operatorId", operator))
	card.Record, err = checkedReturn(address, card.Record, err)
	return card, err
}

// ReturnPhotoLinks получает временные ссылки на фото спора для оператора.
func (c *Client) ReturnPhotoLinks(
	ctx context.Context, address returns.Address, operator string,
) ([]ports.ReturnPhotoLink, error) {
	return c.returnPhotoLinks(ctx, address, "operatorId", operator)
}

// BuyerReturnPhotoLinks получает временные ссылки на фото владельца заявки.
func (c *Client) BuyerReturnPhotoLinks(
	ctx context.Context, address returns.Address, buyer ids.UUID,
) ([]ports.ReturnPhotoLink, error) {
	return c.returnPhotoLinks(ctx, address, "buyerId", string(buyer))
}

func (c *Client) returnPhotoLinks(
	ctx context.Context, address returns.Address, viewerKey, viewerID string,
) ([]ports.ReturnPhotoLink, error) {
	suffix := returnSuffix(address, "/photos", viewerKey, viewerID)
	return getReturn[[]ports.ReturnPhotoLink](ctx, c, address, suffix)
}

// ResolveReturn передаёт команду оператора магазину.
func (c *Client) ResolveReturn(
	ctx context.Context, address returns.Address, body ports.ResolveReturn,
) (returns.Card, error) {
	call := returnCall{
		address: address,
		method:  http.MethodPost,
		suffix:  "/" + string(address.ID) + "/resolve",
		status:  http.StatusOK,
	}
	card, err := postReturn[returns.Card](ctx, c, call, body)
	card.Record, err = checkedReturn(address, card.Record, err)
	return card, err
}

func returnSuffix(address returns.Address, action, key, value string) string {
	return "/" + string(address.ID) + action + "?" + key + "=" + url.QueryEscape(value)
}

func checkedReturn(address returns.Address, answer returns.Record, err error) (returns.Record, error) {
	if err != nil {
		return returns.Record{}, err
	}
	if answer.Address != address || !answer.Valid() {
		return returns.Record{}, ErrInvalidResponse
	}
	return answer, nil
}

func getReturn[T any](ctx context.Context, c *Client, address returns.Address, suffix string) (T, error) {
	return sendReturn[T](ctx, c, returnCall{
		address: address,
		method:  http.MethodGet,
		suffix:  suffix,
		status:  http.StatusOK,
	})
}

func postReturn[T any](ctx context.Context, c *Client, call returnCall, payload any) (T, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		var zero T
		return zero, err
	}
	call.body = bytes.NewReader(raw)
	call.size = int64(len(raw))
	call.contentType = "application/json"
	return sendReturn[T](ctx, c, call)
}

func sendReturn[T any](ctx context.Context, c *Client, call returnCall) (T, error) {
	var zero T
	address := call.address
	path := returnBasePath + string(address.TenantID) + "/checkouts/" + address.ExternalCheckoutID +
		"/groups/" + address.GroupID + "/returns" + call.suffix
	request, err := c.platformRequest(ctx, call.method, path, call.body)
	if err != nil {
		return zero, err
	}
	request.ContentLength = call.size
	if call.contentType != "" {
		request.Header.Set("Content-Type", call.contentType)
	}
	reply, err := c.http.Do(request)
	if err != nil {
		return zero, transportFailure(err)
	}
	defer func() { _ = reply.Body.Close() }()
	if reply.StatusCode != call.status {
		failure := responseRefusal(call.method, path, address.TenantID, reply, returnRefusal)
		if errors.Is(failure, returns.ErrUnavailable) {
			// Код справочника пришёл от магазина. Он не свидетельствует об отказе общего шлюза.
			return zero, &ports.PickupCatalogFailure{Cause: returns.ErrUnavailable}
		}
		return zero, failure
	}
	var result returnResponse[T]
	if err := decodeResponse(reply.Body, &result); err != nil {
		return zero, err
	}
	if !result.OK || result.Data == nil {
		return zero, ErrInvalidResponse
	}
	return *result.Data, nil
}

func returnRefusal(_ string, _ string, _ ids.TenantID, reply *http.Response) error {
	var refusal errorJSON
	if err := decodeResponse(reply.Body, &refusal); err != nil {
		return err
	}
	if translated, ok := returnRefusals[refusal.Code]; ok {
		return translated
	}
	return ErrUnavailable.WithMessage("магазин отклонил запрос возврата: " + refusal.Code)
}
