package participant

import "time"

// ApplyContentCopy сохраняет разрешение из успешного снимка настроек.
func (p *Participant) ApplyContentCopy(allowed bool, now time.Time) bool {
	if p.state.AllowContentCopy == allowed {
		return false
	}
	p.state.AllowContentCopy = allowed
	p.touch(now)
	return true
}
