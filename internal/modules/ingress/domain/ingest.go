package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
)

type IngestStatus string

const (
	IngestEnabled  IngestStatus = "enabled"
	IngestDisabled IngestStatus = "disabled"
	IngestArchived IngestStatus = "archived"
)

// Ingest 接入端点：免身份 webhook 入口，token 即凭证。
type Ingest struct {
	ID        uint64
	PublicID  string
	OwnerID   string
	Name      string
	Source    string // prometheus / zeus / agent
	Token     string
	Status    IngestStatus
	Config    Config
	CreatedAt time.Time
	UpdatedAt time.Time
}

func normalizeIngestName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "name is required")
	}
	if utf8.RuneCountInString(name) > 128 || strings.ContainsAny(name, "\r\n\x00") {
		return "", kerrors.New(kerrors.CodeInvalidArgument, "invalid name")
	}
	return name, nil
}

func NewIngest(publicID, ownerID, name, source, token string, cfg Config, now time.Time) (*Ingest, error) {
	switch source {
	case "prometheus", "zeus", "agent", "generic":
	default:
		return nil, ErrSourceUnknown
	}
	name, err := normalizeIngestName(name)
	if err != nil {
		return nil, err
	}
	return &Ingest{
		PublicID: publicID, OwnerID: ownerID, Name: name, Source: source,
		Token: token, Status: IngestEnabled, Config: cfg, CreatedAt: now, UpdatedAt: now,
	}, nil
}

func (i *Ingest) Update(name string, cfg Config, now time.Time) error {
	if i.Status == IngestArchived {
		return kerrors.New(kerrors.CodeConflict, "archived ingest cannot be updated")
	}
	name, err := normalizeIngestName(name)
	if err != nil {
		return err
	}
	i.Name = name
	i.Config = cfg
	i.UpdatedAt = now
	return nil
}

func (i *Ingest) Archive(now time.Time) {
	i.Status = IngestArchived
	i.UpdatedAt = now
}

func (i *Ingest) RotateToken(token string, now time.Time) error {
	if token == "" {
		return kerrors.New(kerrors.CodeInvalidArgument, "token is required")
	}
	i.Token = token
	i.UpdatedAt = now
	return nil
}

// EndpointURLPath 返回免身份入口路径（展示用）。
func (i *Ingest) EndpointPath() string {
	return "/api/v1/ingest/" + i.Token
}
