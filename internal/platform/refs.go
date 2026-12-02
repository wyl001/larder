package platform

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// CanonicalPath turns a path chosen by the user into the absolute, cleaned
// form used for identity. It does not touch the filesystem.
func CanonicalPath(path string) (string, error) {
	// The path comes from a system picker: leading or trailing spaces can be
	// part of a file name, so only an empty path is refused, never trimmed.
	if path == "" {
		return "", errors.New("路径不能为空")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("解析路径：%w", err)
	}
	return cleanCanonical(abs), nil
}

func cleanCanonical(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		// A drive letter is case-insensitive; the rest of the path is not.
		if len(path) >= 2 && path[1] == ':' {
			path = strings.ToUpper(path[:1]) + path[1:]
		}
	}
	return path
}

// CurrentPlatform is the name stored with a reference so a library moved to
// another computer keeps the origin of its paths.
func CurrentPlatform() string { return runtime.GOOS }

// LocalRef identifies a path on this computer. Platform and Canonical form
// the identity together, so the same file saved from two platforms stays
// two records rather than one that cannot open on either.
type LocalRef struct {
	Platform  string
	Canonical string
	URI       string
}

// NewLocalRef builds the identity and URI of an absolute path.
func NewLocalRef(path string) (LocalRef, error) {
	canonical, err := CanonicalPath(path)
	if err != nil {
		return LocalRef{}, err
	}
	uri, err := FileURI(canonical)
	if err != nil {
		return LocalRef{}, err
	}
	return LocalRef{Platform: CurrentPlatform(), Canonical: canonical, URI: uri}, nil
}

// Key is the value stored in resources.reference_key.
func (r LocalRef) Key() string { return r.Platform + ":" + r.Canonical }

// FileURI renders a canonical path as a file:// URI with escaping, so
// spaces, Chinese characters and reserved characters survive a round trip.
func FileURI(canonical string) (string, error) {
	if !filepath.IsAbs(canonical) {
		return "", errors.New("必须是绝对路径")
	}
	slashed := filepath.ToSlash(canonical)
	if runtime.GOOS == "windows" && len(slashed) >= 2 && slashed[1] == ':' {
		// A drive letter is part of the path, not the URI's host.
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String(), nil
}

// PathFromURI is the inverse of FileURI on the platform that wrote it.
func PathFromURI(uri string) (string, error) {
	parsed, err := url.Parse(uri)
	if err != nil {
		return "", fmt.Errorf("解析文件地址：%w", err)
	}
	if parsed.Scheme != "file" {
		return "", errors.New("不是文件地址")
	}
	path := parsed.Path
	if parsed.Host != "" {
		// UNC: file://server/share/path
		path = "//" + parsed.Host + parsed.Path
	}
	if runtime.GOOS == "windows" {
		if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
		path = strings.ReplaceAll(path, "/", `\`)
	}
	if path == "" {
		return "", errors.New("文件地址没有路径")
	}
	return cleanCanonical(path), nil
}

// WebRef identifies a network address. Its identity is the same on every
// platform: a URL and a Git repository link to the same place are one
// record, and moving the library to another computer keeps them.
type WebRef struct {
	URL string
}

// NewWebRef validates and normalizes an HTTP(S) address. Path, query and
// fragment are kept as typed; only the parts that are equivalent by the URL
// standard (scheme, host case, default port) are folded.
func NewWebRef(raw string) (WebRef, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return WebRef{}, errors.New("网址不能为空")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return WebRef{}, fmt.Errorf("网址格式不正确：%w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return WebRef{}, errors.New("只支持 http 或 https 网址")
	}
	if parsed.Host == "" {
		return WebRef{}, errors.New("网址缺少主机名")
	}
	if parsed.User != nil {
		return WebRef{}, errors.New("网址不能包含用户名或密码")
	}
	parsed.Scheme = scheme
	parsed.Host = strings.ToLower(parsed.Host)
	if (scheme == "http" && parsed.Port() == "80") || (scheme == "https" && parsed.Port() == "443") {
		// Dropping the port must keep the brackets of an IPv6 host: without
		// them the address is not a URL any more, and the same site would be
		// saved twice under two identities.
		if host := parsed.Hostname(); strings.Contains(host, ":") {
			parsed.Host = "[" + host + "]"
		} else {
			parsed.Host = host
		}
	}
	return WebRef{URL: parsed.String()}, nil
}

// Key is the value stored in resources.reference_key.
func (r WebRef) Key() string { return "web:" + r.URL }
