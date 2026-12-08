package domain

import "time"

type Status string

const (
	StatusEnabled  Status = "enabled"
	StatusDisabled Status = "disabled"
	StatusArchived Status = "archived"
)

type Channel struct {
	ID                   uint64
	PublicID             string
	OwnerID              string
	Name                 string
	Type                 string
	Status               Status
	Config               map[string]any
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type Credential struct {
	ChannelID  uint64
	Ciphertext []byte
	KeyVersion string
}

func NewChannel(publicID, ownerID, name, typ string, cfg map[string]any, now time.Time) (*Channel, error) {
	if name == "" || typ == "" {
		return nil, ErrConfigInvalid
	}
	return &Channel{
		PublicID: publicID, OwnerID: ownerID, Name: name, Type: typ,
		Status: StatusEnabled, Config: cfg, CreatedAt: now, UpdatedAt: now,
	}, nil
}

func (c *Channel) Update(name string, cfg map[string]any, now time.Time) error {
	if c.Status == StatusArchived {
		return ErrDisabled
	}
	if name == "" {
		return ErrConfigInvalid
	}
	c.Name = name
	c.Config = cfg
	c.UpdatedAt = now
	return nil
}

func (c *Channel) Archive(now time.Time) {
	c.Status = StatusArchived
	c.UpdatedAt = now
}