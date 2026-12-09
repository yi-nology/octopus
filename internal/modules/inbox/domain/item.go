package domain

import "time"

// Item 站内收件箱条目：每条实际投递的入站事件一条（owner=接入端点归属人）。
type Item struct {
	ID         uint64
	PublicID   string
	OwnerID    string
	Source     string // prometheus / zeus / agent
	Priority   string // vars["priority"] 或 severity，缺省 info
	Title      string
	Content    string
	ReadAt     *time.Time
	DigestedAt *time.Time
	CreatedAt  time.Time
}

// DigestConfig digest 摘要任务：到期聚合归属人未消化 inbox 行发送到绑定通道。
type DigestConfig struct {
	ID           uint64
	PublicID     string
	OwnerID      string
	Name         string
	ChannelID    string // public id
	TemplateID   string // public id；空 = 默认摘要文本
	WindowHours  int
	Enabled      bool
	LastDigestAt *time.Time // NULL = 未跑过
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Due 是否到期：enabled 且（未跑过 或 now - last >= window）。
func (c *DigestConfig) Due(now time.Time) bool {
	if !c.Enabled || c.WindowHours <= 0 {
		return false
	}
	if c.LastDigestAt == nil {
		return true
	}
	return now.Sub(*c.LastDigestAt) >= time.Duration(c.WindowHours)*time.Hour
}

// Cutoff 聚合下界：上次 digest 时刻（未跑过则 now-window）。
func (c *DigestConfig) Cutoff(now time.Time) time.Time {
	if c.LastDigestAt != nil {
		return *c.LastDigestAt
	}
	return now.Add(-time.Duration(c.WindowHours) * time.Hour)
}
