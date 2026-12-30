// SPDX-FileCopyrightText: 2026 caixw
//
// SPDX-License-Identifier: MIT

// Package locales 本地化数据
package locales

import (
	"embed"
	"io/fs"

	wl "github.com/issue9/watermark/v2/locales"
)

//go:embed *.yaml
var locales embed.FS

// All 当前框架依赖的所有本地化内容
func All() []fs.FS { return []fs.FS{locales, wl.Locales} }
