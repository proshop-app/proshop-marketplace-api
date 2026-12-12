package delivery

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func writeCityError(w http.ResponseWriter, r *http.Request, err error) {
	var limited *appbuyer.RegionLimitError
	if errors.As(err, &limited) {
		seconds := max(1, int(math.Ceil(limited.RetryAfter.Seconds())))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
	}
	httpkit.WriteError(w, r, err)
}
