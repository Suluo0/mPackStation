package launcher

// GameIdentity is provided by the launcher from the actual child handle.
type GameIdentity struct {
	PID     int    `json:"pid"`
	Created uint64 `json:"created"`
}
