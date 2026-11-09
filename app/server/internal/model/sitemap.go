package model

import "time"

// SitemapEntry 是生成 sitemap 用的投影：只够拼出一个
// <url><loc>…</loc><lastmod>…</lastmod></url> 元素。
//
// 它住在 model 而不是 repository：handler 层要用它来渲染爬虫文件，
// 而 handler 不允许 import 数据访问层。它是纯粹的数据形状，不含查询语义。
type SitemapEntry struct {
	ID        string    `gorm:"column:id"`
	Slug      string    `gorm:"column:slug"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}
