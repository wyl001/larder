package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/platform"
	"github.com/wyl001/larder/internal/store"

	"golang.org/x/net/html"
)

// Import kinds name what a user chose in the import menu. They are also the
// file suffixes the pickers offer.
const (
	ImportJSON = "json"
	ImportCSV  = "csv"
	ImportHTML = "html"
)

// ErrImportSource reports a file this program cannot import.
var ErrImportSource = errors.New("不能从这个文件导入")

// ImportResult is what an import did, in the terms the window reports. The
// warnings name information the source format cannot carry, so a CSV import
// says which collection and tag memberships it could not restore instead of
// dropping them silently.
type ImportResult struct {
	ResourcesCreated      int
	ResourcesReused       int
	Skipped               int
	CollectionsCreated    int
	TagsCreated           int
	UnresolvedCollections int
	UnresolvedTags        int
	Warnings              []string
}

// Message is the one-line summary the data dialog shows.
func (r ImportResult) Message() string {
	parts := []string{fmt.Sprintf("已导入 %d 条收藏（新增 %d，复用 %d）",
		r.ResourcesCreated+r.ResourcesReused, r.ResourcesCreated, r.ResourcesReused)}
	if r.CollectionsCreated > 0 || r.TagsCreated > 0 {
		parts = append(parts, fmt.Sprintf("新建集合 %d 个、标签 %d 个", r.CollectionsCreated, r.TagsCreated))
	}
	if r.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("跳过 %d 条无法识别的记录", r.Skipped))
	}
	if r.UnresolvedCollections > 0 || r.UnresolvedTags > 0 {
		parts = append(parts, fmt.Sprintf("%d 条资源的集合归属、%d 条资源的标签归属无法恢复",
			r.UnresolvedCollections, r.UnresolvedTags))
	}
	parts = append(parts, r.Warnings...)
	return strings.Join(parts, "；")
}

// ImportFiles imports one JSON export, CSV export or browser bookmark file.
// The kind is what the user chose; a file whose contents do not match is
// refused instead of being guessed at.
func (l *Library) ImportFiles(ctx context.Context, kind, source string) (ImportResult, error) {
	switch kind {
	case ImportJSON:
		return l.ImportJSON(ctx, source)
	case ImportCSV:
		return l.ImportCSV(ctx, source)
	case ImportHTML:
		return l.ImportBookmarks(ctx, source)
	default:
		return ImportResult{}, fmt.Errorf("%w：未知导入类型 %q", ErrImportSource, kind)
	}
}

// ImportJSON merges a JSON export into the library. Resources are matched by
// their reference, the same rule a normal save uses: an existing record is
// reused and keeps its name and note, while the imported collections and tags
// are added to it. Collections and tags are matched by identifier first, then a
// tag by name, so importing into a library that already has them does not
// duplicate the tree.
func (l *Library) ImportJSON(ctx context.Context, source string) (ImportResult, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return ImportResult{}, fmt.Errorf("%w：读取文件：%v", ErrImportSource, err)
	}
	var document ExportDocument
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return ImportResult{}, fmt.Errorf("%w：不是 Larder JSON 导出：%v", ErrImportSource, err)
	}
	if document.Format != ExportFormat {
		return ImportResult{}, fmt.Errorf("%w：文件格式标识不是 %q", ErrImportSource, ExportFormat)
	}
	if document.Version > ExportVersion {
		return ImportResult{}, fmt.Errorf("%w：导出格式版本 %d 高于本程序支持的 %d", ErrImportSource, document.Version, ExportVersion)
	}
	return l.importDocument(ctx, document, true)
}

// ImportCSV merges a CSV export into the library. A CSV only holds resources,
// not the definitions of the collections and tags it names; memberships whose
// identifiers already exist are kept, and the ones that do not are counted in
// the result so the user knows what the format could not carry.
func (l *Library) ImportCSV(ctx context.Context, source string) (ImportResult, error) {
	file, err := os.Open(source)
	if err != nil {
		return ImportResult{}, fmt.Errorf("%w：读取文件：%v", ErrImportSource, err)
	}
	defer file.Close()
	reader := csv.NewReader(file)
	rows, err := reader.ReadAll()
	if err != nil {
		return ImportResult{}, fmt.Errorf("%w：读取 CSV：%v", ErrImportSource, err)
	}
	if len(rows) == 0 {
		return ImportResult{}, fmt.Errorf("%w：CSV 没有表头", ErrImportSource)
	}
	index := map[string]int{}
	for i, column := range rows[0] {
		index[column] = i
	}
	if err := requireColumns(index); err != nil {
		return ImportResult{}, err
	}
	document := ExportDocument{Format: ExportFormat, Version: ExportVersion}
	for line, row := range rows[1:] {
		if len(row) != len(rows[0]) {
			return ImportResult{}, fmt.Errorf("%w：第 %d 行的列数与表头不一致", ErrImportSource, line+2)
		}
		resource, err := csvResource(row, index, line+2)
		if err != nil {
			return ImportResult{}, err
		}
		document.Resources = append(document.Resources, resource)
	}
	result, err := l.importDocument(ctx, document, false)
	if err != nil {
		return ImportResult{}, err
	}
	result.Warnings = append(result.Warnings,
		"CSV 只包含资源，不包含集合与标签的名称；如需完整往返，请使用 JSON 导出")
	return result, nil
}

// requireColumns checks the header of an exported CSV, so a file of another
// shape is refused with the missing names rather than imported as empty rows.
func requireColumns(index map[string]int) error {
	var missing []string
	for _, column := range csvHeader() {
		if _, ok := index[column]; !ok {
			missing = append(missing, column)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w：CSV 缺少列 %s", ErrImportSource, strings.Join(missing, "、"))
	}
	return nil
}

func csvResource(row []string, index map[string]int, line int) (ExportResource, error) {
	at := func(column string) string { return row[index[column]] }
	parse := func(column string) (time.Time, error) {
		value := strings.TrimSpace(at(column))
		if value == "" {
			return time.Time{}, nil
		}
		parsed, err := time.Parse(exportTimeLayout, value)
		if err != nil {
			return time.Time{}, fmt.Errorf("%w：第 %d 行的 %s 不是时间：%v", ErrImportSource, line, column, err)
		}
		return parsed, nil
	}
	optional := func(column string) (*time.Time, error) {
		parsed, err := parse(column)
		if err != nil || parsed.IsZero() {
			return nil, err
		}
		return &parsed, nil
	}
	created, err := parse("createdAt")
	if err != nil {
		return ExportResource{}, err
	}
	updated, err := parse("updatedAt")
	if err != nil {
		return ExportResource{}, err
	}
	opened, err := optional("openedAt")
	if err != nil {
		return ExportResource{}, err
	}
	checked, err := optional("checkedAt")
	if err != nil {
		return ExportResource{}, err
	}
	collections, err := jsonStrings(at("collections"))
	if err != nil {
		return ExportResource{}, fmt.Errorf("%w：第 %d 行的 collections：%v", ErrImportSource, line, err)
	}
	tags, err := jsonStrings(at("tags"))
	if err != nil {
		return ExportResource{}, fmt.Errorf("%w：第 %d 行的 tags：%v", ErrImportSource, line, err)
	}
	return ExportResource{
		ID: at("id"), Type: at("type"), Name: at("name"), URI: at("uri"), Path: at("path"),
		Note: at("note"), Status: at("status"), CreatedAt: created, UpdatedAt: updated,
		OpenedAt: opened, CheckedAt: checked, Collections: collections, Tags: tags,
	}, nil
}

func jsonStrings(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal([]byte(value), &list); err != nil {
		return nil, err
	}
	return list, nil
}

// importDocument is the shared merge of a JSON document and a CSV's rows.
// withDefinitions says the document carries collection and tag definitions;
// without them (CSV) the memberships are matched against what the library
// already has.
func (l *Library) importDocument(ctx context.Context, document ExportDocument, withDefinitions bool) (ImportResult, error) {
	var result ImportResult
	err := l.database.Access(ctx, func(session *store.Session) error {
		existingCollections, err := session.ListCollections()
		if err != nil {
			return err
		}
		existingTags, err := session.ListTags()
		if err != nil {
			return err
		}
		collectionIDs := map[string]bool{}
		for _, collection := range existingCollections {
			collectionIDs[collection.ID] = true
		}
		tagIDs := map[string]bool{}
		for _, tag := range existingTags {
			tagIDs[tag.ID] = true
		}

		collectionMap := map[string]string{}
		tagMap := map[string]string{}
		if withDefinitions {
			var created int
			collectionMap, created, err = l.importCollections(session, document.Collections, collectionIDs)
			if err != nil {
				return err
			}
			result.CollectionsCreated += created
			tagMap, created, err = l.importTags(session, document.Tags, tagIDs)
			if err != nil {
				return err
			}
			result.TagsCreated += created
		}

		for _, exported := range document.Resources {
			collections, missingCollections := mapIDs(exported.Collections, collectionMap, collectionIDs)
			tags, missingTags := mapIDs(exported.Tags, tagMap, tagIDs)
			if missingCollections > 0 {
				result.UnresolvedCollections++
			}
			if missingTags > 0 {
				result.UnresolvedTags++
			}
			created, reused, err := l.importResource(session, exported, collections, tags)
			if err != nil {
				return err
			}
			result.ResourcesCreated += created
			result.ResourcesReused += reused
			if created == 0 && reused == 0 {
				result.Skipped++
			}
		}
		return nil
	})
	return result, err
}

// mapIDs resolves identifiers from the imported file to this library. An
// identifier the import created or found is mapped; one that only exists in
// the library is used as is; anything else is missing and reported, so a
// format that could not carry the association does not drop it silently. The
// count is the number of distinct missing identifiers.
func mapIDs(ids []string, mapped map[string]string, existing map[string]bool) ([]string, int) {
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	missing := 0
	for _, id := range ids {
		actual := ""
		if mappedID, ok := mapped[id]; ok {
			actual = mappedID
		} else if existing[id] {
			actual = id
		}
		if actual == "" {
			missing++
			continue
		}
		if !seen[actual] {
			seen[actual] = true
			out = append(out, actual)
		}
	}
	return out, missing
}

// importCollections creates the collections of an exported tree and returns
// the mapping from exported identifier to this library's identifier. Existing
// identifiers keep their names and places; a new collection is inserted with
// its exported identifier, and its parent is applied once every parent exists.
func (l *Library) importCollections(session *store.Session, collections []ExportCollection, existing map[string]bool) (map[string]string, int, error) {
	mapping := map[string]string{}
	createdIDs := map[string]bool{}
	exportedOf := map[string]string{}
	created := 0
	for _, collection := range collections {
		if collection.ID == "" {
			collection.ID = l.newID()
		}
		name := strings.TrimSpace(collection.Name)
		if name == "" {
			continue
		}
		if existing[collection.ID] {
			mapping[collection.ID] = collection.ID
			continue
		}
		id := collection.ID
		for attempt := 0; ; attempt++ {
			err := session.InsertCollection(domain.Collection{
				ID: id, Name: name, CreatedAt: collectionTime(collection.CreatedAt),
			})
			if err == nil {
				break
			}
			if !errors.Is(err, domain.ErrConflict) || attempt > 4 {
				return nil, 0, err
			}
			id = l.newID()
		}
		mapping[collection.ID] = id
		createdIDs[id] = true
		exportedOf[id] = collection.ID
		existing[id] = true
		created++
	}
	// Apply parents only to the collections this import created. An existing
	// collection keeps the place it had: an import must not rearrange the
	// library it is merged into.
	desired := map[string]string{}
	order := make([]string, 0, len(createdIDs))
	for _, collection := range collections {
		actual, ok := mapping[collection.ID]
		if !ok || !createdIDs[actual] {
			continue
		}
		parentID := ""
		if mappedParent, ok := mapping[collection.ParentID]; ok {
			parentID = mappedParent
		} else if existing[collection.ParentID] {
			parentID = collection.ParentID
		}
		if parentID == actual {
			parentID = ""
		}
		desired[actual] = parentID
		order = append(order, actual)
	}
	trimCycles(desired)
	for _, id := range order {
		parentID := desired[id]
		if err := session.MoveCollection(id, parentID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, 0, err
		}
	}
	return mapping, created, nil
}

// trimCycles cuts the edge that closes a cycle in a planned parent tree, so a
// malformed export becomes a root instead of detaching part of the tree.
func trimCycles(desired map[string]string) {
	for id := range desired {
		seen := map[string]bool{id: true}
		for current := desired[id]; current != ""; current = desired[current] {
			if seen[current] {
				desired[id] = ""
				break
			}
			seen[current] = true
		}
	}
}

func collectionTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC().Truncate(time.Millisecond)
	}
	return t.UTC()
}

// importTags creates or finds the exported tags, returning the mapping from
// exported identifier to this library's tag identifier.
func (l *Library) importTags(session *store.Session, tags []ExportTag, existing map[string]bool) (map[string]string, int, error) {
	mapping := map[string]string{}
	created := 0
	for _, tag := range tags {
		name := strings.TrimSpace(tag.Name)
		if name == "" {
			continue
		}
		if existing[tag.ID] {
			mapping[tag.ID] = tag.ID
			continue
		}
		if found, ok, err := session.FindTagByName(name); err != nil {
			return nil, 0, err
		} else if ok {
			mapping[tag.ID] = found.ID
			continue
		}
		id := tag.ID
		if id == "" {
			id = l.newID()
		}
		for attempt := 0; ; attempt++ {
			err := session.InsertTag(domain.Tag{ID: id, Name: name})
			if err == nil {
				break
			}
			if !errors.Is(err, domain.ErrConflict) || attempt > 4 {
				return nil, 0, err
			}
			// The identifier or the name was taken; a lookup finds the name's
			// owner, and a fresh identifier resolves an identifier collision.
			if found, ok, findErr := session.FindTagByName(name); findErr != nil {
				return nil, 0, findErr
			} else if ok {
				id = found.ID
				break
			}
			id = l.newID()
		}
		mapping[tag.ID] = id
		existing[id] = true
		created++
	}
	return mapping, created, nil
}

// importResource merges one exported resource. It reports whether the record
// was created or reused; neither means the row was not usable and was skipped.
func (l *Library) importResource(session *store.Session, exported ExportResource, collections, tags []string) (int, int, error) {
	reference, kind, ok := importReference(exported)
	if !ok {
		return 0, 0, nil
	}
	name := exported.Name
	if strings.TrimSpace(name) == "" {
		name = reference.fallbackName()
	}
	note := exported.Note

	existing, found, err := session.FindByReference(reference.key)
	if err != nil {
		return 0, 0, err
	}
	if found {
		if existing.DeletedAt != nil {
			if err := session.RestoreResource(existing.ID); err != nil {
				return 0, 0, err
			}
		}
		if err := mergeResourceCollections(session, existing.ID, collections); err != nil {
			return 0, 0, err
		}
		if err := mergeResourceTags(session, existing.ID, tags); err != nil {
			return 0, 0, err
		}
		return 0, 1, nil
	}

	id := exported.ID
	now := l.now()
	createdAt, updatedAt := exported.CreatedAt, exported.UpdatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}
	candidate := store.NewResource{
		Resource: domain.Resource{
			ID:        id,
			Type:      kind,
			Name:      name,
			URI:       reference.uri,
			Path:      reference.canonical,
			Note:      note,
			Status:    importStatus(exported.Status),
			CreatedAt: createdAt.UTC(),
			UpdatedAt: updatedAt.UTC(),
			OpenedAt:  utcPointer(exported.OpenedAt),
			CheckedAt: utcPointer(exported.CheckedAt),
		},
		ReferenceKey:   reference.key,
		SourcePlatform: reference.platform,
		Metadata:       "{}",
		SearchText:     searchText(name, reference, note),
	}
	for attempt := 0; ; attempt++ {
		if candidate.ID == "" {
			candidate.ID = l.newID()
		}
		err := session.InsertResource(candidate)
		if err == nil {
			break
		}
		if !errors.Is(err, domain.ErrConflict) || attempt > 4 {
			return 0, 0, err
		}
		// The reference owner was looked up already, so the conflict is a
		// taken identifier: keep the resource under a fresh one.
		candidate.ID = l.newID()
	}
	if err := session.SetResourceTimes(candidate.ID, candidate.OpenedAt, candidate.CheckedAt); err != nil {
		return 0, 0, err
	}
	if len(collections) > 0 {
		if err := session.SetResourceCollections(candidate.ID, collections); err != nil {
			return 0, 0, err
		}
	}
	if len(tags) > 0 {
		if err := session.SetResourceTags(candidate.ID, tags); err != nil {
			return 0, 0, err
		}
	}
	return 1, 0, nil
}

// importReference rebuilds the identity of an exported resource without
// reading the path: a local reference is parsed from its URI, a web address is
// normalized by the same rule a save uses.
func importReference(exported ExportResource) (reference, domain.Type, bool) {
	kind := domain.Type(exported.Type)
	switch {
	case kind.Local():
		path, err := platform.PathFromURI(exported.URI)
		if err != nil {
			path = exported.Path
		}
		ref, err := resolveLocal(path, kind)
		if err != nil {
			return reference{}, "", false
		}
		return ref, kind, true
	case kind.Link():
		ref, err := resolveWeb(exported.URI)
		if err != nil {
			return reference{}, "", false
		}
		return ref, kind, true
	default:
		return reference{}, "", false
	}
}

func importStatus(value string) domain.Status {
	switch status := domain.Status(value); status {
	case domain.StatusActive, domain.StatusMissing, domain.StatusUnavailable, domain.StatusUnknown:
		return status
	default:
		return domain.StatusUnknown
	}
}

func utcPointer(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	value := t.UTC()
	return &value
}

// mergeResourceCollections adds the imported memberships to the record's
// existing ones; a reused record keeps what it had.
func mergeResourceCollections(session *store.Session, id string, wanted []string) error {
	if len(wanted) == 0 {
		return nil
	}
	current, err := session.CollectionsOf(id)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(current)+len(wanted))
	seen := map[string]bool{}
	for _, collection := range current {
		if !seen[collection.ID] {
			seen[collection.ID] = true
			ids = append(ids, collection.ID)
		}
	}
	for _, collection := range wanted {
		if !seen[collection] {
			seen[collection] = true
			ids = append(ids, collection)
		}
	}
	return session.SetResourceCollections(id, ids)
}

func mergeResourceTags(session *store.Session, id string, wanted []string) error {
	if len(wanted) == 0 {
		return nil
	}
	current, err := session.TagsOf(id)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(current)+len(wanted))
	seen := map[string]bool{}
	for _, tag := range current {
		if !seen[tag.ID] {
			seen[tag.ID] = true
			ids = append(ids, tag.ID)
		}
	}
	for _, tag := range wanted {
		if !seen[tag] {
			seen[tag] = true
			ids = append(ids, tag)
		}
	}
	return session.SetResourceTags(id, ids)
}

// bookmark is one link of a browser bookmark file, with the folder path it
// appeared under.
type bookmark struct {
	Title  string
	URL    string
	Folder []string
}

// ImportBookmarks merges a browser bookmark export. The Netscape format keeps
// folders as nested DL lists; the title, address and folder path are read from
// it, the folders become collections, and links use the same reference rule as
// any other save, so a link already in the library is reused and keeps its
// name and note.
func (l *Library) ImportBookmarks(ctx context.Context, source string) (ImportResult, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return ImportResult{}, fmt.Errorf("%w：读取文件：%v", ErrImportSource, err)
	}
	bookmarks, folders, err := parseBookmarks(data)
	if err != nil {
		return ImportResult{}, err
	}
	var result ImportResult
	err = l.database.Access(ctx, func(session *store.Session) error {
		existing, err := session.ListCollections()
		if err != nil {
			return err
		}
		byParentName := map[string]string{}
		for _, collection := range existing {
			byParentName[collection.ParentID+"\x00"+collection.Name] = collection.ID
		}
		folderIDs := map[string]string{}
		for _, path := range folders {
			id, created, err := l.ensureFolder(session, path, byParentName)
			if err != nil {
				return err
			}
			result.CollectionsCreated += created
			folderIDs[strings.Join(path, "\x00")] = id
		}
		for _, entry := range bookmarks {
			reference, err := resolveWeb(entry.URL)
			if err != nil {
				result.Skipped++
				continue
			}
			name := strings.TrimSpace(entry.Title)
			if name == "" {
				name = reference.fallbackName()
			}
			collections := make([]string, 0, len(entry.Folder))
			for i := range entry.Folder {
				if id, ok := folderIDs[strings.Join(entry.Folder[:i+1], "\x00")]; ok {
					collections = append(collections, id)
				}
			}
			exported := ExportResource{
				Type: string(domain.TypeURL), Name: name, URI: reference.uri,
				Collections: collections,
			}
			created, reused, err := l.importResource(session, exported, collections, nil)
			if err != nil {
				return err
			}
			result.ResourcesCreated += created
			result.ResourcesReused += reused
			if created == 0 && reused == 0 {
				result.Skipped++
			}
		}
		return nil
	})
	return result, err
}

// ensureFolder makes one folder path, reusing a collection of the same name
// under the same parent. It reports how many collections it created; every
// missing level of the path counts once, because a path prefix is a folder of
// its own.
func (l *Library) ensureFolder(session *store.Session, path []string, byParentName map[string]string) (string, int, error) {
	parent := ""
	created := 0
	for _, name := range path {
		key := parent + "\x00" + name
		if id, ok := byParentName[key]; ok {
			parent = id
			continue
		}
		id := l.newID()
		if err := session.InsertCollection(domain.Collection{ID: id, Name: name, ParentID: parent, CreatedAt: l.now()}); err != nil {
			return "", 0, err
		}
		byParentName[key] = id
		parent = id
		created++
	}
	return parent, created, nil
}

// parseBookmarks reads the Netscape bookmark format with a tolerant HTML
// tokenizer. It returns the links and every folder path, including empty
// folders, in the order they appear.
func parseBookmarks(data []byte) ([]bookmark, [][]string, error) {
	tokenizer := html.NewTokenizer(bytes.NewReader(data))
	var stack []string
	var folders [][]string
	seenFolders := map[string]bool{}
	var entries []bookmark
	pendingFolder := ""
	inHeading, inLink := false, false
	var text strings.Builder
	href := ""
	recordFolder := func(path []string) {
		key := strings.Join(path, "\x00")
		if key == "" || seenFolders[key] {
			return
		}
		seenFolders[key] = true
		folders = append(folders, append([]string(nil), path...))
	}
	currentPath := func() []string {
		path := make([]string, 0, len(stack))
		for _, name := range stack {
			if name != "" {
				path = append(path, name)
			}
		}
		return path
	}
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			if err := tokenizer.Err(); err != nil && !errors.Is(err, io.EOF) {
				return nil, nil, fmt.Errorf("%w：解析书签：%v", ErrImportSource, err)
			}
			return entries, folders, nil
		case html.StartTagToken:
			name, hasAttr := tokenizer.TagName()
			switch string(name) {
			case "h3":
				inHeading = true
				text.Reset()
			case "a":
				inLink = true
				text.Reset()
				href = ""
				pendingFolder = ""
				for hasAttr {
					key, value, more := tokenizer.TagAttr()
					if string(key) == "href" {
						href = string(value)
					}
					hasAttr = more
				}
			case "dl":
				stack = append(stack, pendingFolder)
				pendingFolder = ""
			}
		case html.TextToken:
			if inHeading || inLink {
				text.Write(tokenizer.Text())
			}
		case html.EndTagToken:
			name, _ := tokenizer.TagName()
			switch string(name) {
			case "h3":
				inHeading = false
				name := strings.TrimSpace(text.String())
				pendingFolder = name
				if name != "" {
					recordFolder(append(currentPath(), name))
				}
			case "a":
				inLink = false
				entries = append(entries, bookmark{
					Title: strings.TrimSpace(text.String()), URL: strings.TrimSpace(href), Folder: currentPath(),
				})
			case "dl":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
		}
	}
}
