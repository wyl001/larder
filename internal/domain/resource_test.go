package domain

import "testing"

func TestTypeClassification(t *testing.T) {
	for _, typ := range []Type{TypeFile, TypeFolder, TypeImage, TypeVideo} {
		if !typ.Local() || typ.Link() {
			t.Errorf("%s 分类不正确", typ)
		}
	}
	for _, typ := range []Type{TypeURL, TypeGitRepo} {
		if typ.Local() || !typ.Link() {
			t.Errorf("%s 分类不正确", typ)
		}
	}
	if Type("").Local() || Type("").Link() {
		t.Error("未知类型被归入本地或网络")
	}
}

func TestLabelsAreStable(t *testing.T) {
	if TypeFile.String() != "文件" || TypeGitRepo.String() != "Git 仓库" {
		t.Error("类型标签改变")
	}
	if StatusUnknown.String() != "未检查" || StatusMissing.String() != "缺失" {
		t.Error("状态标签改变")
	}
}
