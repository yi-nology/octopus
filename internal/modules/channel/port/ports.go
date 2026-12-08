package port

import (
	"context"
	"time"

	"github.com/yi-nology/octopus-v2/internal/modules/channel/domain"
	"github.com/yi-nology/octopus-v2/pkg/botplugin"
)

type ListFilter struct {
	OwnerID  string
	All      bool
	Type     string
	Status   string
	Page     int
	PageSize int
}

type Repository interface {
	Create(ctx context.Context, ch *domain.Channel, cred *domain.Credential) error
	Update(ctx context.Context, ch *domain.Channel, cred *domain.Credential) error
	GetByID(ctx context.Context, id uint64) (*domain.Channel, error)
	GetByPublicID(ctx context.Context, ownerID, publicID string) (*domain.Channel, error)
	List(ctx context.Context, f ListFilter) ([]*domain.Channel, int64, error)
	Archive(ctx context.Context, ownerID, publicID string) error
	GetCredential(ctx context.Context, channelID uint64) (*domain.Credential, error)
}

type Cipher interface {
	Encrypt([]byte) ([]byte, string, error)
	Decrypt([]byte, string) ([]byte, error)
}

type BotCatalog interface {
	List() []botplugin.Manifest
	Get(name string) (botplugin.Manifest, bool)
	Validate(ctx context.Context, name string, config map[string]any) error
}

type Snapshot struct {
	ID        uint64
	PublicID  string
	OwnerID   string
	Name      string
	Type      string
	Status    string
	Config    map[string]any
	Secret    map[string]any
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Reader interface {
	GetSnapshot(ctx context.Context, ownerID, publicID string) (*Snapshot, error)
	GetSnapshotByID(ctx context.Context, channelID uint64) (*Snapshot, error)
}
