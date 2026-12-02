package ui

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg
var iconFiles embed.FS

var iconSet map[string]*ui.SVG

func init() {
	entries, err := fs.ReadDir(iconFiles, "icons")
	if err != nil {
		panic(fmt.Sprintf("读取图标失败：%v", err))
	}
	iconSet = make(map[string]*ui.SVG, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".svg") {
			continue
		}
		data, err := iconFiles.ReadFile(path.Join("icons", entry.Name()))
		if err != nil {
			panic(fmt.Sprintf("读取图标 %s 失败：%v", entry.Name(), err))
		}
		name := strings.TrimSuffix(entry.Name(), ".svg")
		iconSet[name] = ui.MustParseSVG(data)
	}
}

// icon returns an embedded Lucide icon by name. A missing name falls back to
// layers, so a typo is visible in one spot instead of making a control vanish.
func icon(name string) *ui.SVG {
	if svg := iconSet[name]; svg != nil {
		return svg
	}
	return iconSet["layers"]
}
