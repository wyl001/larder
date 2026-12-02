// Package perf builds the fixed dataset and query set the search is measured
// with. It is test tooling: no application code imports it, and a release
// build does not contain it.
//
// The dataset is mixed on purpose, because the approved measurement counts
// local files, folders, web addresses, Git repositories, Chinese and English
// names, readable paths, notes, and collection and tag memberships. It
// records what it wrote, so a test can search both for rows that match and for
// rows that do not.
package perf

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"

	"github.com/egoist/mygo/plugins/sqlite"
)

// Dataset records the fixed sample and the identifiers a query needs.
type Dataset struct {
	Resources   int
	Collections []domain.Collection
	Tags        []domain.Tag
}

// Scope is the sample size the approved measurement uses. It is an acceptance
// size, not a limit on how many resources a library may keep.
const Scope = 10_000

// The names and notes mix Chinese and English, and a few fixed samples make
// the fixed query set match a known field: an English name for the case
// folding, a long name, a literal % and _, and an exact address to search for.
var (
	zhNames = []string{"季度报告", "会议记录", "设计稿", "预算表", "读书笔记", "旅行照片", "合同草稿", "项目计划", "接口文档", "测试数据"}
	enNames = []string{"Quarterly-Report", "Design-Notes", "Budget-Plan", "Roadmap", "Invoice"}
	notes   = []string{"下次会议讨论预算", "已完成初稿", "需要补充引用来源", "归档前请核对", "与设计稿一起看", ""}
	exts    = []string{".txt", ".md", ".pdf", ".png", ".mp4", ".docx", ".csv"}
)

// Seed writes count resources into db, assigns collections and tags to a part
// of them, and returns the identifiers a query needs. The names, paths and
// notes are generated from a fixed sequence, so two runs produce the same
// sample.
func Seed(ctx context.Context, db *store.Store, count int) (Dataset, error) {
	library := service.New(db)
	dataset, err := seedCollections(ctx, library)
	if err != nil {
		return Dataset{}, err
	}
	if err := seedTags(ctx, library, &dataset); err != nil {
		return Dataset{}, err
	}

	ids := make([]string, 0, count)
	for i := range count {
		draft := draftFor(i)
		saved, err := library.Save(ctx, draft)
		if err != nil {
			return Dataset{}, fmt.Errorf("写入第 %d 条样本：%w", i, err)
		}
		ids = append(ids, saved.Resource.ID)
	}
	dataset.Resources = len(ids)
	if err := assignMemberships(ctx, db, ids, dataset); err != nil {
		return Dataset{}, err
	}
	return dataset, nil
}

func seedCollections(ctx context.Context, library *service.Library) (Dataset, error) {
	var dataset Dataset
	for _, name := range []string{"工作", "个人", "学习", "资料"} {
		root, err := library.CreateCollection(ctx, "", name)
		if err != nil {
			return Dataset{}, err
		}
		dataset.Collections = append(dataset.Collections, root)
		for child := range 2 {
			c, err := library.CreateCollection(ctx, root.ID, fmt.Sprintf("%s-%d", name, child+1))
			if err != nil {
				return Dataset{}, err
			}
			dataset.Collections = append(dataset.Collections, c)
		}
	}
	return dataset, nil
}

func seedTags(ctx context.Context, library *service.Library, dataset *Dataset) error {
	for index := range 30 {
		tag, _, err := library.CreateTag(ctx, fmt.Sprintf("标签%02d", index+1))
		if err != nil {
			return err
		}
		dataset.Tags = append(dataset.Tags, tag)
	}
	return nil
}

// draftFor builds the i-th sample: a deterministic mix of local and web
// resources whose names, paths and notes use both scripts.
func draftFor(i int) service.Draft {
	name := zhNames[i%len(zhNames)] + " " + fmt.Sprintf("%04d", i%1000)
	switch {
	case i%5 == 3:
		// The English names use an index that leaves every tenth sample its
		// Chinese name, so both scripts are always present.
		name = enNames[i%len(enNames)] + " " + fmt.Sprintf("%04d", i%1000)
	case i%97 == 0:
		name = strings.Repeat("季度复盘", 10) + fmt.Sprintf(" %04d", i%1000)
	}
	if i%7 == 0 {
		name = "报告 " + name
	}
	note := notes[i%len(notes)]
	switch i {
	case 42:
		name = "接口文档 0042"
	case 43:
		name = "Quarterly-Report 2024"
		note = "REPORT 复核完成"
	case 44:
		note = "完成度 100% 待复核"
	case 45:
		name = "项目计划 a_b 对照表"
	}
	switch i % 10 {
	case 7, 8:
		host := "example.com"
		if i%2 == 0 {
			host = "example.org"
		}
		path := fmt.Sprintf("/docs/%d/%s", i, strings.ReplaceAll(name, " ", "-"))
		url := "https://" + host + path
		kind := domain.TypeURL
		if i%10 == 8 && i%3 == 0 {
			kind = domain.TypeGitRepo
		}
		return service.Draft{Type: kind, Name: name, URL: url, Note: note}
	default:
		ext := exts[i%len(exts)]
		kind := domain.TypeFile
		switch {
		case i%10 == 6:
			kind = domain.TypeFolder
			ext = ""
		case i%10 == 9:
			kind = domain.TypeImage
		case i%23 == 0:
			kind = domain.TypeVideo
			ext = ".mp4"
		}
		// The year directory grows with the sample index, so two runs always
		// produce distinct references even though the names repeat.
		dir := filepath.Join("/Users/perf", []string{"work", "home", "study", "资料"}[i%4],
			fmt.Sprintf("%d-%02d", 2020+i/1000, i%12+1))
		path := filepath.Join(dir, name+ext)
		return service.Draft{Type: kind, Name: name, Path: path, Note: note}
	}
}

// assignMemberships gives part of the sample a collection and part a tag. It
// writes the association rows directly in batches: the search only reads the
// stored associations, and going through the service once per resource would
// make seeding dominate the measurement.
func assignMemberships(ctx context.Context, db *store.Store, ids []string, dataset Dataset) error {
	const batchSize = 500
	return db.Access(ctx, func(session *store.Session) error {
		batch := make([]sqlite.Statement, 0, batchSize*2)
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			_, err := session.Transaction(batch)
			batch = batch[:0]
			return err
		}
		// Every resource belongs to at least one collection and carries at
		// least one tag, so a filter query always has members; some belong to
		// two, which also covers the "one row per resource" case.
		for index, id := range ids {
			collections := []domain.Collection{dataset.Collections[index%len(dataset.Collections)]}
			if index%3 == 0 {
				collections = append(collections, dataset.Collections[(index+5)%len(dataset.Collections)])
			}
			for _, collection := range collections {
				batch = append(batch, sqlite.Statement{
					SQL:  `INSERT INTO resource_collections (resource_id, collection_id) VALUES (?1, ?2)`,
					Args: []any{id, collection.ID},
				})
			}
			tags := []domain.Tag{dataset.Tags[index%len(dataset.Tags)]}
			if index%4 == 0 {
				tags = append(tags, dataset.Tags[(index+7)%len(dataset.Tags)])
			}
			for _, tag := range tags {
				batch = append(batch, sqlite.Statement{
					SQL:  `INSERT INTO resource_tags (resource_id, tag_id) VALUES (?1, ?2)`,
					Args: []any{id, tag.ID},
				})
			}
			if len(batch) >= batchSize*2 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		return flush()
	})
}

// QuerySet is one fixed query of the measurement, named for the report.
type QuerySet struct {
	Name  string
	Query domain.Query
}

// Queries is the fixed set the approved measurement repeats: 25 kinds
// covering names, paths, addresses, notes, misses and the type, collection and
// tag combinations, in both scripts. Every kind but the deliberate miss
// matches at least one sample; the performance test asserts it, so a change to
// the sample cannot silently turn a query into an empty scan.
func (d Dataset) Queries() []QuerySet {
	collection := d.Collections[0]
	tag := d.Tags[0]
	return []QuerySet{
		{"中文名称", domain.Query{Keyword: "季度报告"}},
		{"英文名称大小写", domain.Query{Keyword: "REPORT"}},
		{"名称局部", domain.Query{Keyword: "会议记"}},
		{"固定名称", domain.Query{Keyword: "接口文档 0042"}},
		{"长名称", domain.Query{Keyword: "季度复盘"}},
		{"路径片段", domain.Query{Keyword: "/Users/perf/work"}},
		{"路径中文", domain.Query{Keyword: "资料/2024"}},
		{"网址主机", domain.Query{Keyword: "example.org"}},
		{"网址路径", domain.Query{Keyword: "/docs/17/"}},
		{"备注", domain.Query{Keyword: "下次会议讨论预算"}},
		{"备注中文局部", domain.Query{Keyword: "补充引用"}},
		{"未命中", domain.Query{Keyword: "绝对不存在的关键词"}},
		{"单字高频", domain.Query{Keyword: "报"}},
		{"百分号字面", domain.Query{Keyword: "100%"}},
		{"下划线字面", domain.Query{Keyword: "a_b"}},
		{"类型文件", domain.Query{Type: domain.TypeFile}},
		{"类型网址", domain.Query{Type: domain.TypeURL}},
		{"类型网址加关键词", domain.Query{Keyword: "example", Type: domain.TypeURL}},
		{"集合", domain.Query{CollectionID: collection.ID}},
		{"集合加关键词", domain.Query{Keyword: "报告", CollectionID: collection.ID}},
		{"标签", domain.Query{TagID: tag.ID}},
		{"标签加关键词", domain.Query{Keyword: "会议", TagID: tag.ID}},
		{"类型加集合", domain.Query{Type: domain.TypeFile, CollectionID: collection.ID}},
		{"四个条件", domain.Query{Keyword: "报告", Type: domain.TypeFile, CollectionID: collection.ID, TagID: tag.ID}},
		{"空关键词", domain.Query{}},
	}
}
