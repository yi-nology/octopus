package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

const maxChannelNameRunes = 128

func normalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxChannelNameRunes || strings.ContainsAny(name, "\r\n\x00") {
		return "", ErrConfigInvalid
	}
	return name, nil
}

type Status string

const (
	StatusEnabled  Status = "enabled"
	StatusDisabled Status = "disabled"
	StatusArchived Status = "archived"
)

type Channel struct {
	ID        uint64
	PublicID  string
	OwnerID   string
	Name      string
	Type      string
	Status    Status
	Config    map[string]any
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Credential struct {
	ChannelID  uint64
	Ciphertext []byte
	KeyVersion string
}

func NewChannel(publicID, ownerID, name, typ string, cfg map[string]any, now time.Time) (*Channel, error) {
	name, err := normalizeName(name)
	if err != nil || typ == "" {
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
	name, err := normalizeName(name)
	if err != nil {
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
