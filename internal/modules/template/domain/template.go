package domain

import (
	"time"

	kerrors "github.com/yi-nology/octopus-v2/internal/kernel/errors"
)

var (
	ErrNotFound      = kerrors.New(kerrors.CodeTemplateNotFound, "template not found")
	ErrNameConflict  = kerrors.New(kerrors.CodeTemplateNameConflict, "template name already exists")
	ErrRenderFailed  = kerrors.New(kerrors.CodeTemplateRenderFailed, "template render failed")
	ErrConfigInvalid = kerrors.New(kerrors.CodeInvalidArgument, "invalid template")
)

type Status string

const (
	StatusEnabled  Status = "enabled"
	StatusDisabled Status = "disabled"
	StatusArchived Status = "archived"
)

type Template struct {
	ID          uint64
	PublicID    string
	OwnerID     string
	Name        string
	Description string
	Content     string
	Variables   []string
	Status      Status
	Version     int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func NewTemplate(publicID, ownerID, name, description, content string, variables []string, now time.Time) (*Template, error) {
	if name == "" || content == "" {
		return nil, ErrConfigInvalid
	}
	return &Template{
		PublicID: publicID, OwnerID: ownerID, Name: name, Description: description,
		Content: content, Variables: variables, Status: StatusEnabled, Version: 1,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

func (t *Template) Update(name, description, content string, variables []string, now time.Time) error {
	if t.Status == StatusArchived {
		return ErrConfigInvalid
	}
	if name == "" || content == "" {
		return ErrConfigInvalid
	}
	t.Name = name
	t.Description = description
	t.Content = content
	t.Variables = variables
	t.Version++
	t.UpdatedAt = now
	return nil
}

func (t *Template) Archive(now time.Time) {
	t.Status = StatusArchived
	t.UpdatedAt = now
}
