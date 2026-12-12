package messaging

type requeueTasksJSON struct {
	Kind  string `json:"kind"`
	After int64  `json:"after,string"`
	Limit int    `json:"limit"`
}

type requeuedTasksJSON struct {
	IDs   []string `json:"ids"`
	After string   `json:"after"`
}
