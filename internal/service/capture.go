package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"

	"golang.org/x/net/html"
)

// PageMeta is what saving a website address learned about the page. A
// capture that went offline or timed out leaves both fields empty, so the
// save still happens and the title and icon can be filled in later.
type PageMeta struct {
	Title string
	// Icon is the address of the page's icon, resolved against the page so it
	// can be opened later; empty when the page has no icon or it could not be
	// chosen.
	Icon string
}

// fetchPage reads a page to find its title and icon. It is a variable so a
// test can serve a page or fail without a network.
var fetchPage = fetchPageHTTP

// captureTimeout bounds how long saving a website waits for the page. The
// save must not hang on a slow site: when the bound passes the record is
// saved without a title and icon, as when offline.
var captureTimeout = 3 * time.Second

// maxPageBytes bounds how much of a page is read before the title and icon
// are looked for in what arrived.
const maxPageBytes = 512 << 10

// capturePage reads the title and icon of a page. Any failure is reported as
// an empty PageMeta and an error for the caller to ignore: nothing the page
// says can stop the address from being saved.
func capturePage(ctx context.Context, raw string) (PageMeta, error) {
	ctx, cancel := context.WithTimeout(ctx, captureTimeout)
	defer cancel()
	return fetchPage(ctx, raw)
}

func fetchPageHTTP(ctx context.Context, raw string) (PageMeta, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return PageMeta{}, err
	}
	request.Header.Set("Accept", "text/html,application/xhtml+xml")
	client := &http.Client{Timeout: captureTimeout}
	response, err := client.Do(request)
	if err != nil {
		return PageMeta{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return PageMeta{}, fmt.Errorf("页面返回 HTTP %d", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); contentType != "" && !strings.Contains(strings.ToLower(contentType), "html") {
		return PageMeta{}, fmt.Errorf("不是 HTML 页面：%s", contentType)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxPageBytes))
	if err != nil {
		return PageMeta{}, err
	}
	return parsePageMeta(body, response.Request.URL.String()), nil
}

// parsePageMeta reads the title and the icon link of an HTML document. The
// base URL resolves a relative icon address. The first usable <link
// rel="icon"> wins; "shortcut icon" and "apple-touch-icon" are accepted as
// fallbacks, since sites and bookmark bars use them too.
func parsePageMeta(body []byte, base string) PageMeta {
	var title string
	var icons []string
	inTitle := false
	current := ""
	tokenizer := html.NewTokenizer(strings.NewReader(string(body)))
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			return finishPageMeta(title, icons, base)
		case html.StartTagToken:
			name, hasAttr := tokenizer.TagName()
			switch string(name) {
			case "title":
				inTitle = true
			case "link":
				href, rel := "", ""
				for hasAttr {
					key, value, more := tokenizer.TagAttr()
					switch string(key) {
					case "href":
						href = strings.TrimSpace(string(value))
					case "rel":
						rel = strings.ToLower(strings.TrimSpace(string(value)))
					}
					hasAttr = more
				}
				if href != "" && isIconRel(rel) {
					icons = append(icons, href)
				}
			case "base":
				for hasAttr {
					key, value, more := tokenizer.TagAttr()
					if string(key) == "href" {
						if parsed, err := url.Parse(strings.TrimSpace(string(value))); err == nil && parsed.IsAbs() {
							base = parsed.String()
						}
					}
					hasAttr = more
				}
			}
		case html.TextToken:
			if inTitle {
				current += string(tokenizer.Text())
			}
		case html.EndTagToken:
			name, _ := tokenizer.TagName()
			if string(name) == "title" {
				inTitle = false
				if strings.TrimSpace(current) != "" {
					title = strings.TrimSpace(current)
				}
			}
		}
	}
}

func isIconRel(rel string) bool {
	for _, word := range strings.Fields(rel) {
		switch word {
		case "icon", "shortcut", "apple-touch-icon", "apple-touch-icon-precomposed":
			return true
		}
	}
	return false
}

// finishPageMeta resolves the first usable icon against the page address.
func finishPageMeta(title string, icons []string, base string) PageMeta {
	meta := PageMeta{Title: strings.Join(strings.Fields(title), " ")}
	parsedBase, err := url.Parse(base)
	if err != nil {
		return meta
	}
	for _, icon := range icons {
		if parsed, err := url.Parse(icon); err == nil {
			meta.Icon = parsedBase.ResolveReference(parsed).String()
			break
		}
	}
	return meta
}

// SaveWebsite saves a website address, filling in the page title and icon
// when the page can be read. The page is read before the library is touched,
// so an offline save, a timeout or a page without a title all end in the
// record being saved with whatever was learned — never in an error.
func (l *Library) SaveWebsite(ctx context.Context, draft Draft) (SaveResult, error) {
	if draft.Type == "" {
		draft.Type = domain.TypeURL
	}
	if draft.Type != domain.TypeURL && draft.Type != domain.TypeGitRepo {
		return SaveResult{}, fmt.Errorf("%w：%s不是网页地址", domain.ErrInvalid, draft.Type)
	}
	var meta PageMeta
	// Only a website has a page title and icon to capture. A Git repository
	// address is saved as the address itself, even where a server would also
	// answer it with HTML.
	if draft.Type == domain.TypeURL {
		if _, err := resolveWeb(draft.URL); err == nil {
			// The address is valid, so asking the page cannot change whether
			// the save is allowed; only what was learned is kept.
			meta, _ = capturePage(ctx, strings.TrimSpace(draft.URL))
		}
	}
	if strings.TrimSpace(draft.Name) == "" {
		draft.Name = meta.Title
	}
	metadata := websiteMetadataJSON(meta)
	if metadata == "" {
		// Nothing was learned, or the user supplied everything: the plain
		// save is exactly what the user's input always produced.
		return l.Save(ctx, draft)
	}
	return l.saveWithMetadata(ctx, draft, metadata)
}

// websiteMetadataJSON describes the captured page: its title and icon.
// Nothing learned means an empty string, so the plain metadata is stored.
func websiteMetadataJSON(meta PageMeta) string {
	if meta.Title == "" && meta.Icon == "" {
		return ""
	}
	payload := struct {
		Title string `json:"title,omitempty"`
		Icon  string `json:"icon,omitempty"`
	}{meta.Title, meta.Icon}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// WebMetadata reads the stored page metadata of a web record, for the
// inspector and tests. A record without it returns empty fields.
func (l *Library) WebMetadata(ctx context.Context, id string) (PageMeta, error) {
	var meta PageMeta
	err := l.database.Access(ctx, func(session *store.Session) error {
		raw, err := session.ResourceMetadata(id)
		if err != nil {
			return err
		}
		if strings.TrimSpace(raw) == "" || raw == "{}" {
			return nil
		}
		var decoded struct {
			Title string `json:"title"`
			Icon  string `json:"icon"`
		}
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			// A local record's metadata has another shape; for a web record
			// asking for page metadata that is simply no page metadata.
			return nil
		}
		meta = PageMeta{Title: decoded.Title, Icon: decoded.Icon}
		return nil
	})
	return meta, err
}

// DropDrafts turns paths dropped from the system into drafts, one per path.
// A directory becomes a folder draft and anything else a file draft; the
// file's type (image, video, other) is what the add menu would ask the user,
// and a dropped path is not opened or copied. A path that names nothing still
// produces a draft: saving it records the reference and reports it missing
// when checked, rather than silently doing nothing.
func DropDrafts(paths []string) []Draft {
	drafts := make([]Draft, 0, len(paths))
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		kind := domain.TypeFile
		if info, err := statPath(path); err == nil && info.IsDir() {
			kind = domain.TypeFolder
		}
		drafts = append(drafts, Draft{Type: kind, Path: path})
	}
	return drafts
}

// statPath reads the kind of a dropped path; it is a variable so a test can
// describe a destination without creating it.
var statPath = os.Stat

// DropError wraps a failure to save one dropped path so a batch of drops
// reports every path it could not add instead of stopping at the first.
type DropError struct {
	Path string
	Err  error
}

func (e *DropError) Error() string { return e.Path + "：" + e.Err.Error() }
func (e *DropError) Unwrap() error { return e.Err }

// SaveDropped saves every path dropped from the system as a local reference
// and reports the drafts that failed. Nothing is moved, copied or changed;
// saving is the same rule as the add menu.
func (l *Library) SaveDropped(ctx context.Context, paths []string) ([]SaveResult, []error) {
	drafts := DropDrafts(paths)
	results := make([]SaveResult, 0, len(drafts))
	var failures []error
	for _, draft := range drafts {
		result, err := l.Save(ctx, draft)
		if err != nil {
			failures = append(failures, &DropError{Path: draft.Path, Err: err})
			continue
		}
		results = append(results, result)
	}
	return results, failures
}

// DropSummary is the one-line notice for results and failures of a drop.
func DropSummary(results []SaveResult, failures []error) string {
	message := fmt.Sprintf("已收藏 %d 项", len(results))
	if len(failures) > 0 {
		message += fmt.Sprintf("，%d 项失败：%s", len(failures), failures[0].Error())
		if len(failures) > 1 {
			message += "…"
		}
	}
	return message
}
