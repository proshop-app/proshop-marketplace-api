package participant

import (
	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

func toParticipantJSON(view appparticipant.View) participantJSON {
	p := view.Participant
	out := participantJSON{
		Card: operatorCardJSON{
			Logo:   p.StoreCard.Profile.Logo,
			Mark:   p.StoreCard.Profile.Mark,
			Cover:  p.StoreCard.Profile.Cover,
			Hidden: append([]participant.CardHidden{}, p.StoreCard.Hidden...),
		},
		CardReady:         p.StoreCard.Readiness.Ready,
		CardMissing:       append([]string{}, p.StoreCard.Readiness.Missing...),
		AwaitingReview:    p.AwaitingReview,
		DeliveryValid:     view.DeliveryValid,
		LastDecision:      toParticipationDecision(p.LastDecision),
		ProbationOffers:   view.ProbationOffers,
		Trust:             p.Trust,
		ApprovedOffers:    p.ApprovedOffers,
		TenantID:          string(p.TenantID),
		Delivery:          p.Delivery,
		Slug:              p.Slug,
		Name:              p.Name,
		Stage:             string(p.Stage),
		Enabled:           p.Enabled,
		TenantStatus:      string(view.TenantStatus),
		Visible:           view.Visibility.Visible,
		CheckoutAvailable: view.Visibility.CheckoutAvailable,
		Version:           p.Version,
		CreatedAt:         p.CreatedAt.UTC(),
		UpdatedAt:         p.UpdatedAt.UTC(),
	}
	if !p.SettingsSyncedAt.IsZero() {
		synced := p.SettingsSyncedAt.UTC()
		out.SettingsSyncedAt = &synced
	}

	return out
}
