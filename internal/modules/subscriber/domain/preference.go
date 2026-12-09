package domain

import "time"

// Preference 订阅偏好：uid 即网关身份（zeus iam userId），唯一。
type Preference struct {
	UID           string
	Channels      []string
	Sources       []string // 空 = 全部来源
	QuietStartMin int      // 当日分钟偏移；start==end 表示未启用免打扰
	QuietEndMin   int
	Enabled       bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// InQuietWindow 是否处于免打扰窗口（urgent 由调用方直通，不经此判断）。
func (p *Preference) InQuietWindow(now time.Time) bool {
	if p.QuietStartMin == p.QuietEndMin {
		return false
	}
	m := now.Hour()*60 + now.Minute()
	if p.QuietStartMin < p.QuietEndMin {
		return m >= p.QuietStartMin && m < p.QuietEndMin
	}
	// 跨午夜：如 22:00-08:00
	return m >= p.QuietStartMin || m < p.QuietEndMin
}

// SourceAllowed 来源过滤：空 = 全部。
func (p *Preference) SourceAllowed(source string) bool {
	if len(p.Sources) == 0 {
		return true
	}
	for _, s := range p.Sources {
		if s == source {
			return true
		}
	}
	return false
}
