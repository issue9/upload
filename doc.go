// SPDX-FileCopyrightText: 2015-2026 caixw
//
// SPDX-License-Identifier: MIT

// Package upload 提供文件上传的功能
//
// 处理上传文件，若是图片还可以设置水印。
//
//	root, err := os.OpenRoot("./uploads/")
//	if err != nil {
//		panic(err)
//	}
//	defer root.Close()
//
//	s := NewLocalSaver(root, "", nil)
//	u := New(s, 1024*1024*10, ".txt", ".jpg", ".png")
//	u.SetWatermarkFile("./watermark.png", 0, watermark.BottomRight) // 可根据需要设置水印图片
//
//	func(w http.ResponseWriter, r *http.Request) {
//		if r.Method == http.MethodPost {
//			u.Do("files", r) // 执行上传操作
//		}
//	}
package upload
