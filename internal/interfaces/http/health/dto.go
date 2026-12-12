package health

type healthJSON struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}
