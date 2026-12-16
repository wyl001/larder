// Package domain holds the application's typed data and rules that must not
// depend on MyGo, the database or the operating system.
package domain

import (
	"errors"
	"time"
)

// Type is a kind of resource the application can keep.
type Type string

const (
	TypeFile    Type = "FILE"
	TypeFolder  Type = "FOLDER"
	TypeURL     Type = "URL"
	TypeGitRepo Type = "GIT_REPO"
	TypeImage   Type = "IMAGE"
	TypeVideo   Type = "VIDEO"
)

// Local reports whether the type refers to a path on this computer.
func (t Type) Local() bool {
	switch t {
	case TypeFile, TypeFolder, TypeImage, TypeVideo:
		return true
	}
	return false
}

// Link reports whether the type refers to a network address.
func (t Type) Link() bool { return t == TypeURL || t == TypeGitRepo }

// String is the label shown for the type.
func (t Type) String() string {
	switch t {
	case TypeFile:
		return "文件"
	case TypeFolder:
		return "文件夹"
	case TypeURL:
		return "网址"
	case TypeGitRepo:
		return "Git 仓库"
	case TypeImage:
		return "图片"
	case TypeVideo:
		return "视频"
	}
	return string(t)
}

// Status is the last known availability of a resource.
type Status string

const (
	StatusUnknown     Status = "UNKNOWN"
	StatusActive      Status = "ACTIVE"
	StatusMissing     Status = "MISSING"
	StatusUnavailable Status = "UNAVAILABLE"
)

// String is the label shown for the status.
func (s Status) String() string {
	switch s {
	case StatusActive:
		return "可用"
	case StatusMissing:
		return "缺失"
	case StatusUnavailable:
		return "暂不可访问"
	}
	return "未检查"
}

// Resource is one saved reference plus what the user wrote about it.
type Resource struct {
	ID string
	// Type is the resource kind the user chose when saving it.
	Type Type
	// Name is the title shown in lists; it defaults to the file name or
	// address but the user may change it.
	Name string
	// URI is the stored reference: a file:// URI for local resources, the
	// normalized address for web ones. It is the identity of the record
	// together with its reference key.
	URI string
	// Path is the readable local path for display; it is empty for web
	// resources. List and Get fill it from URI.
	Path      string
	Note      string
	Status    Status
	CreatedAt time.Time
	UpdatedAt time.Time
	OpenedAt  *time.Time
	CheckedAt *time.Time
	// DeletedAt is when the record was moved to the recycle bin; nil means
	// it is an ordinary record. A deleted record keeps its place, note,
	// collections and tags so restoring it brings all of them back; the
	// original file was never touched either way.
	DeletedAt   *time.Time
	Collections []string
	Tags        []string
}

// Errors callers distinguish; user-facing text is added by the caller that
// reports them.
var (
	ErrInvalid = errors.New("资源内容无效")
	// ErrConflict reports that a reference, a name or an association is
	// already used by another record; the caller adds which one.
	ErrConflict    = errors.New("与已有记录冲突")
	ErrNotFound    = errors.New("记录不存在")
	ErrUnavailable = errors.New("暂时无法访问该资源")
)
