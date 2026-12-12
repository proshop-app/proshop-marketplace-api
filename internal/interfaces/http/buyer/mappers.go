package buyer

import (
	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
)

func profileResponse(view appbuyer.ProfileView) profileJSON {
	return profileJSON{
		Name:          view.Name,
		Region:        view.Region,
		PickupPoint:   view.PickupPoint,
		Notifications: view.Notifications,
		Alerts:        alertsJSON{PriceDrops: view.Alerts.PriceDrops},
	}
}

func challengeOf(view appbuyer.ChallengeView) challengeJSON {
	return challengeJSON{
		ChallengeID:     string(view.ID),
		Status:          string(view.Status),
		CallPhone:       view.CallPhone,
		CallPhonePretty: view.CallPhonePretty,
		ExpiresAt:       view.ExpiresAt.UTC(),
	}
}

func buyerOf(session appbuyer.IssuedSession) *buyerJSON {
	return &buyerJSON{
		ID:    string(session.Buyer.ID),
		Phone: string(session.Buyer.Phone),
		Exp:   session.AccessExpiresAt.Unix(),
	}
}
