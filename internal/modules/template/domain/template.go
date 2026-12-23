package domain

import (
	"time"
	"unicode/utf8"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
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

// Visibility 模板市场可见性：private 仅本人，public 发布到市场（同部署内全员可导入）。
type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityPublic  Visibility = "public"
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
	Visibility  Visibility
	Version     int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const (
	maxNameRunes        = 128
	maxDescriptionRunes = 512
	maxContentBytes     = 64 << 10
)

func validateTemplateFields(name, description, content string) error {
	if name == "" || content == "" {
		return ErrConfigInvalid
	}
	if utf8.RuneCountInString(name) > maxNameRunes ||
		utf8.RuneCountInString(description) > maxDescriptionRunes ||
		len(content) > maxContentBytes {
		return ErrConfigInvalid
	}
	return nil
}

func NewTemplate(publicID, ownerID, name, description, content string, variables []string, now time.Time) (*Template, error) {
	if err := validateTemplateFields(name, description, content); err != nil {
		return nil, err
	}
	return &Template{
		PublicID: publicID, OwnerID: ownerID, Name: name, Description: description,
		Content: content, Variables: variables, Status: StatusEnabled,
		Visibility: VisibilityPrivate, Version: 1,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

// SetVisibility 发布/取消发布到模板市场；归档模板不可变更。
func (t *Template) SetVisibility(v Visibility, now time.Time) error {
	if v != VisibilityPrivate && v != VisibilityPublic {
		return ErrConfigInvalid
	}
	if t.Status == StatusArchived {
		return ErrConfigInvalid
	}
	t.Visibility = v
	t.UpdatedAt = now
	return nil
}

func (t *Template) Update(name, description, content string, variables []string, now time.Time) error {
	if t.Status == StatusArchived {
		return ErrConfigInvalid
	}
	if err := validateTemplateFields(name, description, content); err != nil {
		return err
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
