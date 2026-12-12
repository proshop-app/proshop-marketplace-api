package delivery

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
)

func pickupResponse(points []delivery.PickupPoint) []pickupPointJSON {
	body := make([]pickupPointJSON, 0, len(points))
	for _, p := range points {
		body = append(body, pickupPointJSON{
			Carrier:    string(p.Carrier),
			Code:       p.Code,
			Name:       p.Name,
			Address:    p.Address,
			City:       p.City,
			RegionCode: p.RegionCode,
			Location: locationJSON{
				Lat: p.Location.Lat,
				Lon: p.Location.Lon,
			},
			Schedule: p.Schedule,
		})
	}

	return body
}
