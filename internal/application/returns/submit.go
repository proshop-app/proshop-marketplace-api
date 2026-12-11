package returns

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

const (
	actionLimit  = 30
	actionWindow = time.Minute
)

// Selection задаёт выбранные позиции и вложения одной группы покупки.
type Selection struct {
	TenantID    ids.TenantID         `json:"tenantId"`
	Items       []returns.Item       `json:"items"`
	PhotoIDs    []ids.UUID           `json:"photoIds,omitempty"`
	PickupPoint *returns.PickupPoint `json:"pickupPoint,omitempty"`
}

// Submission описывает одну подачу покупателя по покупке.
type Submission struct {
	Groups      []Selection          `json:"groups"`
	PickupPoint *returns.PickupPoint `json:"pickupPoint,omitempty"`
	Reason      string               `json:"reason"`
	Comment     string               `json:"comment,omitempty"`
}

// GroupResult содержит отдельный итог команды продавцу.
type GroupResult struct {
	TenantID ids.TenantID
	ID       ids.UUID
	Return   *returns.Record
	Err      error
}

type groupCommand struct {
	address returns.Address
	body    ports.CreateReturn
}

// Submit закрепляет состав подачи и отправляет одну команду на группу.
func (s *Service) Submit(
	ctx context.Context, buyer, purchase, key ids.UUID, input Submission,
) ([]GroupResult, error) {
	if err := input.normalize(); err != nil {
		return nil, err
	}
	if err := s.allowAction(ctx, buyer); err != nil {
		return nil, err
	}
	commands, err := s.prepare(ctx, buyer, purchase, key, input)
	if err != nil {
		return nil, err
	}
	return s.sendCommands(ctx, purchase, commands), nil
}

func (s *Service) prepare(
	ctx context.Context, buyer, purchase, key ids.UUID, input Submission,
) ([]groupCommand, error) {
	tenants := make([]ids.TenantID, 0, len(input.Groups))
	for _, selection := range input.Groups {
		tenants = append(tenants, selection.TenantID)
	}
	var commands []groupCommand
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		repo := tx.Returns()
		groups, err := repo.Groups(ctx, buyer, purchase, tenants)
		if err != nil {
			return err
		}
		if len(groups) != len(tenants) {
			return returns.ErrNotFound
		}
		commands = makeCommands(buyer, purchase, key, groups, input)
		return reserve(ctx, repo, purchase, key, input, commands)
	})
	return commands, err
}

func makeCommands(
	buyer, purchase, key ids.UUID, groups []returns.Address, input Submission,
) []groupCommand {
	selections := make(map[ids.TenantID]Selection, len(input.Groups))
	for _, selection := range input.Groups {
		selections[selection.TenantID] = selection
	}
	commands := make([]groupCommand, 0, len(groups))
	for _, group := range groups {
		selection := selections[group.TenantID]
		address := returnAddress(purchase, key, group)
		point := selection.PickupPoint
		if point == nil {
			point = input.PickupPoint
		}
		commands = append(commands, groupCommand{
			address: address,
			body: ports.CreateReturn{
				ID:      address.ID,
				BuyerID: buyer,
				Items:   selection.Items,
				Reason:  input.Reason,
				Details: returns.Details{
					Comment:     input.Comment,
					PickupPoint: point,
					PhotoIDs:    selection.PhotoIDs,
				},
			},
		})
	}
	return commands
}

func reserve(
	ctx context.Context, repo ports.ReturnStore, purchase, key ids.UUID, input Submission, commands []groupCommand,
) error {
	canonical, err := json.Marshal(input)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(canonical)
	submission := ports.ReturnSubmission{
		PurchaseID: purchase,
		Key:        key,
		Digest:     digest[:],
		Groups:     make([]ports.ReturnIntent, 0, len(commands)),
	}
	for _, command := range commands {
		submission.Groups = append(submission.Groups, ports.ReturnIntent{
			Address: command.address,
			Details: command.body.Details,
		})
	}
	return repo.Reserve(ctx, submission)
}

func (s *Service) sendCommands(ctx context.Context, purchase ids.UUID, commands []groupCommand) []GroupResult {
	results := make([]GroupResult, len(commands))
	var pending sync.WaitGroup
	for i, command := range commands {
		pending.Add(1)
		var record returns.Record
		run := func() error {
			var err error
			record, err = s.shops.CreateReturn(ctx, command.address, command.body)
			return err
		}
		safego.Run("returns.create", run, func(err error) {
			defer pending.Done()
			result := GroupResult{
				TenantID: command.address.TenantID,
				ID:       command.address.ID,
				Err:      shopError(ctx, command.address, err),
			}
			if err == nil {
				record.PurchaseID = purchase
				result.Return = &record
			}
			results[i] = result
		})
	}
	pending.Wait()
	return results
}

func shopError(ctx context.Context, address returns.Address, err error) error {
	if err == nil {
		return nil
	}
	code := errs.CodeOf(err)
	if code == errs.Internal || code == errs.Unavailable {
		slog.WarnContext(
			ctx,
			"команда возврата не подтверждена",
			slog.String("tenantId", string(address.TenantID)),
			slog.String("returnId", string(address.ID)),
			slog.Any("error", err),
		)
		return returns.ErrUnavailable.Wrap(err)
	}
	return err
}

func returnAddress(purchase, key ids.UUID, address returns.Address) returns.Address {
	// UUID зависит от ключа, покупки и магазина. Загрузка и все повторы используют тот же ID.
	seed := "marketplace-return:" + string(purchase) + ":" + string(key) + ":" + string(address.TenantID)
	address.ID = ids.UUIDFromSHA256(seed)
	return address
}

func (input *Submission) normalize() error {
	input.Comment = strings.TrimSpace(input.Comment)
	if !returns.ValidReason(input.Reason) || len(input.Groups) == 0 || len(input.Groups) > cart.MaxLines ||
		len(utf16.Encode([]rune(input.Comment))) > returns.MaxCommentUnits {
		return returns.ErrInput
	}
	legacy := input.PickupPoint != nil
	if legacy {
		if input.PickupPoint.Carrier != "" {
			return returns.ErrInput
		}
		point, err := normalizePickupPoint(*input.PickupPoint)
		if err != nil {
			return err
		}
		input.PickupPoint = &point
	}
	input.Groups = slices.Clone(input.Groups)
	slices.SortFunc(input.Groups, func(a, b Selection) int { return cmp.Compare(a.TenantID, b.TenantID) })
	itemCount := 0
	for i := range input.Groups {
		selection := &input.Groups[i]
		_, err := ids.ParseTenantID(string(selection.TenantID))
		if err != nil || (i > 0 && selection.TenantID == input.Groups[i-1].TenantID) {
			return returns.ErrInput
		}
		if err := selection.normalizePickup(legacy); err != nil {
			return err
		}
		if err := selection.normalize(); err != nil {
			return err
		}
		itemCount += len(selection.Items)
	}
	if itemCount > cart.MaxLines {
		return returns.ErrItems
	}
	return nil
}

func (selection *Selection) normalizePickup(legacy bool) error {
	if legacy {
		if selection.PickupPoint != nil {
			return returns.ErrInput
		}
		return nil
	}
	if selection.PickupPoint == nil || !returns.ValidCarrier(selection.PickupPoint.Carrier) {
		return returns.ErrInput
	}
	point, err := normalizePickupPoint(*selection.PickupPoint)
	if err != nil {
		return err
	}
	selection.PickupPoint = &point
	return nil
}

func normalizePickupPoint(point returns.PickupPoint) (returns.PickupPoint, error) {
	point.ID = strings.TrimSpace(point.ID)
	point.Address = strings.TrimSpace(point.Address)
	if !within(point.ID, returns.MaxPickupIDUnits) || !within(point.Address, returns.MaxPickupAddressUnits) {
		return returns.PickupPoint{}, returns.ErrInput
	}
	return point, nil
}

func (selection *Selection) normalize() error {
	if len(selection.Items) == 0 || len(selection.Items) > returns.MaxGroupItems {
		return returns.ErrItems
	}
	selection.Items = slices.Clone(selection.Items)
	slices.SortFunc(selection.Items, func(a, b returns.Item) int { return cmp.Compare(a.ItemID, b.ItemID) })
	for i, item := range selection.Items {
		_, err := ids.ParseProductID(string(item.ItemID))
		if err != nil || item.Quantity <= 0 ||
			(i > 0 && item.ItemID == selection.Items[i-1].ItemID) {
			return returns.ErrItems
		}
	}
	if len(selection.PhotoIDs) > returns.MaxGroupPhotos {
		return returns.ErrPhoto
	}
	selection.PhotoIDs = slices.Clone(selection.PhotoIDs)
	slices.Sort(selection.PhotoIDs)
	for i, id := range selection.PhotoIDs {
		_, err := ids.ParseUUID(string(id))
		if err != nil || (i > 0 && id == selection.PhotoIDs[i-1]) {
			return returns.ErrPhoto
		}
	}
	return nil
}

func within(value string, limit int) bool {
	return value != "" && len(utf16.Encode([]rune(value))) <= limit
}
