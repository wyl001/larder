package platform

import (
	"bytes"
	"image/png"
	"net/url"
	"runtime"
	"strings"
	"testing"
)

func TestCanonicalPathAndFileURI(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"普通 文件.txt",
		"a+b&c#d?e%f.txt",
		"引号'\"文件.txt",
	} {
		path := dir + "/" + name
		canonical, err := CanonicalPath(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		uri, err := FileURI(canonical)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.HasPrefix(uri, "file://") {
			t.Errorf("%s: URI 不以 file:// 开头：%s", name, uri)
		}
		back, err := PathFromURI(uri)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if back != canonical {
			t.Errorf("%s: 往返后变成 %q，预期 %q", name, back, canonical)
		}
	}
}

func TestCanonicalPathRejectsEmptyAndCleansRelative(t *testing.T) {
	if _, err := CanonicalPath(""); err == nil {
		t.Error("空路径没有报错")
	}
	// A name that starts or ends with a space is a different file, so the
	// path must keep it.
	dir := t.TempDir()
	spaced := dir + "/ 前后空格 .txt"
	canonical, err := CanonicalPath(spaced)
	if err != nil {
		t.Fatal(err)
	}
	if canonical != spaced {
		t.Errorf("路径被裁剪：%q，预期 %q", canonical, spaced)
	}
	if _, err := FileURI("relative/path"); err == nil {
		t.Error("相对路径被当作绝对路径")
	}
	canonical, err = CanonicalPath(".")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(canonical, "/") && runtime.GOOS != "windows" {
		t.Errorf("当前目录不是绝对路径：%q", canonical)
	}
}

func TestWebRefNormalization(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"HTTPS://Example.COM/Path?Q=1#Frag", "https://example.com/Path?Q=1#Frag"},
		{"https://example.com:443/x", "https://example.com/x"},
		{"http://example.com:80/x", "http://example.com/x"},
		{"https://example.com:8443/x", "https://example.com:8443/x"},
		{"https://example.com/中文 路径", "https://example.com/%E4%B8%AD%E6%96%87%20%E8%B7%AF%E5%BE%84"},
	} {
		ref, err := NewWebRef(tc.raw)
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if ref.URL != tc.want {
			t.Errorf("%s 规范化为 %q，预期 %q", tc.raw, ref.URL, tc.want)
		}
		if ref.Key() != "web:"+tc.want {
			t.Errorf("引用键 %q", ref.Key())
		}
	}
}

func TestWebRefRejectsUnsupportedAddresses(t *testing.T) {
	for _, raw := range []string{
		"",
		"   ",
		"ftp://example.com/x",
		"example.com",
		"https://",
		"https://user:pass@example.com/",
		"file:///tmp/x",
	} {
		if _, err := NewWebRef(raw); err == nil {
			t.Errorf("%q 被接受", raw)
		}
	}
}

func TestWebIdentityIsSharedByURLAndGitRepo(t *testing.T) {
	url, err := NewWebRef("https://github.com/egoist/mygo")
	if err != nil {
		t.Fatal(err)
	}
	git, err := NewLocalRef(t.TempDir()) // a local reference, for contrast
	if err != nil {
		t.Fatal(err)
	}
	if url.Key() == git.Key() {
		t.Error("网络引用与本地引用共用身份")
	}
	if !strings.HasPrefix(url.Key(), "web:") {
		t.Errorf("网络引用键 %q 不以 web: 开头", url.Key())
	}
	if !strings.HasPrefix(git.Key(), runtime.GOOS+":") {
		t.Errorf("本地引用键 %q 不含来源平台", git.Key())
	}
}

func TestCheckPathStates(t *testing.T) {
	dir := t.TempDir()
	if state, err := CheckPath(dir); state != PathPresent || err != nil {
		t.Errorf("存在的目录：%v %v", state, err)
	}
	if state, err := CheckPath(dir + "/absent"); state != PathMissing {
		t.Errorf("不存在的路径：%v %v", state, err)
	}
}

func TestReadMetadata(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/sample.TXT"
	if err := writeFile(path, "内容"); err != nil {
		t.Fatal(err)
	}
	meta, err := ReadMetadata(path)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Size == 0 || meta.Ext != ".txt" {
		t.Errorf("元数据不正确：%+v", meta)
	}
}

func TestDefaultPortKeepsIPv6Brackets(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"https://[::1]:443/x", "https://[::1]/x"},
		{"https://[::1]/x", "https://[::1]/x"},
		{"http://[2001:db8::1]:80/y", "http://[2001:db8::1]/y"},
		{"https://[::1]:8443/x", "https://[::1]:8443/x"},
	} {
		ref, err := NewWebRef(tc.raw)
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if ref.URL != tc.want {
			t.Errorf("%s → %q，预期 %q", tc.raw, ref.URL, tc.want)
		}
		if _, err := url.Parse(ref.URL); err != nil {
			t.Errorf("%s 折叠端口后不是合法 URL：%q", tc.raw, ref.URL)
		}
	}
	// The two spellings of one address must be one identity.
	withPort, err := NewWebRef("https://[::1]:443/x")
	if err != nil {
		t.Fatal(err)
	}
	without, err := NewWebRef("https://[::1]/x")
	if err != nil {
		t.Fatal(err)
	}
	if withPort.Key() != without.Key() {
		t.Errorf("IPv6 地址产生两个身份：%q vs %q", withPort.Key(), without.Key())
	}
}

// TestTrayIconIsADecodableSquarePNG guards the tray against a silent
// regression: NewTray treats a nil icon as "no icon", so a broken encoder
// would leave the app without a tray and without an error.
func TestTrayIconIsADecodableSquarePNG(t *testing.T) {
	data := TrayIcon()
	if len(data) == 0 {
		t.Fatal("TrayIcon 返回空")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("托盘图标不是有效 PNG：%v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != bounds.Dy() || bounds.Dx() < 16 {
		t.Fatalf("托盘图标为 %dx%d", bounds.Dx(), bounds.Dy())
	}
	// The shape must be visible: an all-transparent icon shows nothing.
	painted := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
				painted++
			}
		}
	}
	if painted < 100 {
		t.Fatalf("托盘图标只有 %d 个不透明像素", painted)
	}
}
