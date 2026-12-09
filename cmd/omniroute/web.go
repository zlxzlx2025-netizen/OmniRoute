package main

import (
	"embed"
	"io/fs"
)

// 前端构建产物（web/dist）在构建时复制到 cmd/omniroute/webdist。
// 尚未构建前端时目录里只有占位文件，控制面会改为返回 API 说明。
//
//go:embed all:webdist
var webFS embed.FS

func embeddedWeb() fs.FS {
	sub, err := fs.Sub(webFS, "webdist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}
