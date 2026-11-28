package buyer

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ProfilePatch различает отсутствие поля и явный сброс значения.
type ProfilePatch map[string]json.RawMessage

// PatchProfile применяет частичное обновление после чтения профиля.
func (s *Features) PatchProfile(ctx context.Context, id ids.UUID, patch ProfilePatch) (ProfileView, error) {
	if patch == nil {
		return ProfileView{}, buyer.ErrInvalidProfile
	}
	return s.Patch(ctx, id, patch.apply)
}

func (p ProfilePatch) apply(state buyer.ProfileState) (buyer.ProfileState, error) {
	for key, raw := range p {
		var target any
		switch key {
		case "name":
			target = &state.Name
		case "region":
			// Разбор в старый указатель дописал бы прежние поля: ПВЗ с тем же кодом
			// совпал бы с сохранённым и прошёл без проверки справочника.
			state.Region = nil
			target = &state.Region
		case "pickupPoint":
			state.PickupPoint = nil
			target = &state.PickupPoint
		case "notifications":
			target = &state.Notifications
		default:
			return state, buyer.ErrInvalidProfile
		}
		if (key == "name" || key == "notifications") && string(raw) == "null" {
			return state, buyer.ErrInvalidProfile
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(target); err != nil {
			return state, buyer.ErrInvalidProfile.Wrap(err)
		}
	}
	return state, nil
}
