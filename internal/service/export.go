package service

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/store"
)

// Export format names. They identify the file for whoever reads it later, and
// a version says which fields it holds.
const (
	ExportFormat     = "larder-export"
	ExportVersion    = 1
	ExportJSONSuffix = ".json"
	ExportCSVSuffix  = ".csv"
	exportTimeLayout = time.RFC3339Nano
)

// ExportDocument is the JSON export: one object describing the library at one
// moment. It carries the data a user would want back, not the derived columns
// the app keeps for searching (SearchText) or the internals that describe how
// the app stores a reference (ReferenceKey, SourcePlatform): those are
// rebuilt from the user's data, and exporting them would let a reader depend on
// implementation details.
type ExportDocument struct {
	Format      string             `json:"format"`
	Version     int                `json:"version"`
	ExportedAt  time.Time          `json:"exportedAt"`
	Resources   []ExportResource   `json:"resources"`
	Collections []ExportCollection `json:"collections"`
	Tags        []ExportTag        `json:"tags"`
}

// ExportResource is one resource as a JSON export shows it.
type ExportResource struct {
	ID          string     `json:"id"`
	Type        string     `json:"type"`
	Name        string     `json:"name"`
	URI         string     `json:"uri"`
	Path        string     `json:"path,omitempty"`
	Note        string     `json:"note"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	OpenedAt    *time.Time `json:"openedAt,omitempty"`
	CheckedAt   *time.Time `json:"checkedAt,omitempty"`
	Collections []string   `json:"collections"`
	Tags        []string   `json:"tags"`
}

// ExportCollection is one collection, with its parent's identifier so the
// tree survives a later import.
type ExportCollection struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ParentID  string    `json:"parentId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// ExportTag is one tag.
type ExportTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ExportJSON writes the whole library as JSON to target.
func (l *Library) ExportJSON(ctx context.Context, target string) error {
	if err := l.refuseExportTarget(target); err != nil {
		return err
	}
	snapshot, err := l.database.SnapshotOf(ctx)
	if err != nil {
		return err
	}
	document := buildExportDocument(snapshot, l.now())
	return writeExportAtomically(target, ExportJSONSuffix, func(w io.Writer) error {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		// A resource note may hold any character; SetEscapeHTML(false) keeps
		// a note that mentions "<" readable instead of turning it into \u003c.
		encoder.SetEscapeHTML(false)
		return encoder.Encode(document)
	})
}

// ExportCSV writes one line per resource to target. Collections and tags are
// kept in their own cells as a JSON array, which keeps the file readable in a
// spreadsheet and lets a reader recover the identifiers exactly.
func (l *Library) ExportCSV(ctx context.Context, target string) error {
	if err := l.refuseExportTarget(target); err != nil {
		return err
	}
	snapshot, err := l.database.SnapshotOf(ctx)
	if err != nil {
		return err
	}
	document := buildExportDocument(snapshot, l.now())
	return writeExportAtomically(target, ExportCSVSuffix, func(w io.Writer) error {
		writer := csv.NewWriter(w)
		if err := writer.Write(csvHeader()); err != nil {
			return err
		}
		for _, resource := range document.Resources {
			row, err := csvRow(resource)
			if err != nil {
				return err
			}
			if err := writer.Write(row); err != nil {
				return err
			}
		}
		writer.Flush()
		return writer.Error()
	})
}

// refuseExportTarget keeps an export from overwriting the library it reads.
// The same check guards a backup, and it matters more here: a JSON document
// written over the database would leave the app with neither.
func (l *Library) refuseExportTarget(target string) error {
	if strings.TrimSpace(target) == "" {
		return nil // reported by the writer, which owns the wording
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	return refuseLibraryTarget(absolute, l.database.Path())
}

func csvHeader() []string {
	return []string{
		"id", "type", "name", "uri", "path", "note", "status",
		"createdAt", "updatedAt", "openedAt", "checkedAt",
		"collections", "tags",
	}
}

// csvRow renders one resource. The identifiers of the associations are what a
// reader can match against the JSON export or a backup; the names are not
// repeated here because they live in collections and tags.
func csvRow(resource ExportResource) ([]string, error) {
	collections, err := json.Marshal(nonNil(resource.Collections))
	if err != nil {
		return nil, err
	}
	tags, err := json.Marshal(nonNil(resource.Tags))
	if err != nil {
		return nil, err
	}
	return []string{
		resource.ID,
		resource.Type,
		resource.Name,
		resource.URI,
		resource.Path,
		resource.Note,
		resource.Status,
		resource.CreatedAt.Format(exportTimeLayout),
		resource.UpdatedAt.Format(exportTimeLayout),
		formatOptionalTime(resource.OpenedAt),
		formatOptionalTime(resource.CheckedAt),
		string(collections),
		string(tags),
	}, nil
}

func formatOptionalTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(exportTimeLayout)
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// buildExportDocument projects a snapshot into the export shape, including the
// readable path and the association lists per resource.
func buildExportDocument(snapshot store.Snapshot, now time.Time) ExportDocument {
	collectionsOf := map[string][]string{}
	for _, pair := range snapshot.CollectionsOf {
		collectionsOf[pair[0]] = append(collectionsOf[pair[0]], pair[1])
	}
	tagsOf := map[string][]string{}
	for _, pair := range snapshot.TagsOf {
		tagsOf[pair[0]] = append(tagsOf[pair[0]], pair[1])
	}
	document := ExportDocument{
		Format:      ExportFormat,
		Version:     ExportVersion,
		ExportedAt:  now.UTC(),
		Resources:   make([]ExportResource, 0, len(snapshot.Resources)),
		Collections: make([]ExportCollection, 0, len(snapshot.Collections)),
		Tags:        make([]ExportTag, 0, len(snapshot.Tags)),
	}
	for _, resource := range snapshot.Resources {
		document.Resources = append(document.Resources, ExportResource{
			ID:          resource.ID,
			Type:        string(resource.Type),
			Name:        resource.Name,
			URI:         resource.URI,
			Path:        readablePath(resource.URI),
			Note:        resource.Note,
			Status:      string(resource.Status),
			CreatedAt:   resource.CreatedAt.UTC(),
			UpdatedAt:   resource.UpdatedAt.UTC(),
			OpenedAt:    utcOrNil(resource.OpenedAt),
			CheckedAt:   utcOrNil(resource.CheckedAt),
			Collections: nonNil(collectionsOf[resource.ID]),
			Tags:        nonNil(tagsOf[resource.ID]),
		})
	}
	for _, collection := range snapshot.Collections {
		document.Collections = append(document.Collections, ExportCollection{
			ID:        collection.ID,
			Name:      collection.Name,
			ParentID:  collection.ParentID,
			CreatedAt: collection.CreatedAt.UTC(),
		})
	}
	for _, tag := range snapshot.Tags {
		document.Tags = append(document.Tags, ExportTag{ID: tag.ID, Name: tag.Name})
	}
	return document
}

func utcOrNil(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	value := t.UTC()
	return &value
}

// writeExportAtomically writes the export into a temporary file beside target
// and moves it over the target only after it is complete. A canceled or failed
// export leaves the previous file as it was.
func writeExportAtomically(target, suffix string, write func(io.Writer) error) error {
	if target == "" {
		return errors.New("没有选择导出位置")
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(absolute); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("创建导出目录：%w", err)
		}
	}
	temporary, err := os.CreateTemp(filepath.Dir(absolute), "."+filepath.Base(absolute)+".tmp-*")
	if err != nil {
		return fmt.Errorf("创建导出临时文件：%w", err)
	}
	path := temporary.Name()
	defer func() {
		temporary.Close()
		os.Remove(path)
	}()
	if err := write(temporary); err != nil {
		return fmt.Errorf("写入导出%s：%w", suffix, err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("写入导出%s：%w", suffix, err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("写入导出%s：%w", suffix, err)
	}
	return replaceFile(path, absolute)
}

// DefaultExportName is the file name offered for an export of kind.
func DefaultExportName(now time.Time, kind string) string {
	base := "Larder-" + now.Local().Format("20060102-150405")
	if kind == ExportCSVSuffix {
		return base + ExportCSVSuffix
	}
	return base + ExportJSONSuffix
}
