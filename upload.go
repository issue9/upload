// SPDX-FileCopyrightText: 2015-2026 caixw
//
// SPDX-License-Identifier: MIT

//go:generate gomsgs extract -l=und -m -f=yaml -tag=comment -func=github.com/issue9/localeutil.Phrase,github.com/issue9/localeutil.Error,github.com/issue9/localeutil.StringPhrase ./
//go:generate gomsgs update -src=./locales/und.yaml -dest=./locales/zh.yaml

package upload

import (
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/issue9/localeutil"
	"github.com/issue9/watermark/v2"
)

// 常用错误类型
var (
	errNotAllowExt  = localeutil.Error("not allow extension")
	errNotAllowSize = localeutil.Error("the upload file is too large")
	errNoUploadFile = localeutil.Error("no upload file")
)

// Upload 用于处理文件上传
type Upload struct {
	saver     Saver
	maxSize   int64
	exts      []string
	watermark *watermark.Watermark
}

func ErrNotAllowExt() error { return errNotAllowExt }

func ErrNotAllowSize() error { return errNotAllowSize }

func ErrNoUploadFile() error { return errNoUploadFile }

// New 声明文件上传的对象
//
// maxSize 允许上传文件的最大尺寸，单位为 byte；
//
// exts 允许的扩展名，若为空，将不允许任何文件上传；
func New(saver Saver, maxSize int64, exts ...string) *Upload {
	if saver == nil {
		panic("saver 参数不能为 nil")
	}

	// 确保所有的后缀名都是以.作为开始符号的。
	es := make([]string, 0, len(exts))
	for _, ext := range exts {
		if len(ext) == 0 {
			panic("exts 参数不能是空字符串")
		}

		if ext[0] != '.' {
			ext = "." + ext
		}
		es = append(es, strings.ToLower(ext))
	}

	return &Upload{
		saver:   saver,
		maxSize: maxSize,
		exts:    es,
	}
}

// Open [fs.FS] 接口
//
// 等同于 [Saver.Open]
func (u *Upload) Open(name string) (fs.File, error) { return u.saver.Open(name) }

// 判断扩展名是否符合要求
func (u *Upload) isAllowExt(ext string) bool { return slices.Contains(u.exts, ext) }

// Do 执行上传的操作
//
// field 表示用于上传的字段名称；
//
// NOTE: 若是多文件上传，其中某一个文件不符合要求，会中断后续操作，
// 但是已经处理成功的也会返回给用户，所以可能会出现两个返回参数都不为 nil 的情况。
func (u *Upload) Do(field string, r *http.Request) ([]string, error) {
	// 限制请求体上限为 maxSize，避免超大请求被完整接收。
	r.Body = http.MaxBytesReader(nil, r.Body, u.maxSize)
	if err := r.ParseMultipartForm(u.maxSize); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return nil, ErrNotAllowSize()
		}
		return nil, err
	}

	if r.MultipartForm == nil || r.MultipartForm.File == nil {
		return nil, ErrNoUploadFile()
	}

	heads := r.MultipartForm.File[field]
	if len(heads) == 0 {
		return nil, ErrNoUploadFile()
	}

	ret := make([]string, 0, len(heads))
	for _, head := range heads {
		path, err := u.moveFile(head)
		if err != nil {
			return ret, err // 如果出错，则将已经移入目录的文件列表返回给用户。
		}
		ret = append(ret, path)
	}
	return ret, nil
}

// 将上传的文件移到 [Saver]
func (u *Upload) moveFile(head *multipart.FileHeader) (string, error) {
	if head.Size > u.maxSize {
		return "", ErrNotAllowSize()
	}

	extRaw := filepath.Ext(head.Filename)
	base := strings.TrimSuffix(head.Filename, extRaw)

	ext := strings.ToLower(extRaw)
	if !u.isAllowExt(ext) {
		return "", ErrNotAllowExt()
	}

	srcFile, err := head.Open()
	if err != nil {
		return "", err
	}
	defer srcFile.Close()

	var file multipart.File = srcFile
	if u.watermark != nil && watermark.IsAllowExt(ext) {
		file, err = markFile(srcFile, ext, u.watermark)
		if err != nil {
			return "", err
		}
		defer file.Close()
	}

	return u.saver.Save(file, base, ext)
}

// 为图片打上水印并返回可供 [Saver.Save] 使用的内容
//
// 若 src 本身支持写入，则直接原地打水印并按返回的字节数截断；
// 否则（如内存中的 [multipart.File]）从池中获取可复用的缓冲区完成处理，
// 此时返回的 [multipart.File] 需由调用方在内容使用完毕后调用 Close 归还缓冲区。
func markFile(src multipart.File, ext string, wm *watermark.Watermark) (multipart.File, error) {
	var w writer
	var ok bool
	if w, ok = src.(writer); !ok { // src 若本身可读写（如落盘的 *os.File），直接原地打水印，省去一次拷贝。
		w = newWriter()
		if _, err := io.Copy(w, src); err != nil {
			return nil, errors.Join(err, w.Close())
		}
	}

	n, err := wm.Mark(w, ext)
	if err != nil {
		return nil, errors.Join(err, w.Close())
	}

	if err := w.Truncate(n); err != nil {
		return nil, errors.Join(err, w.Close())
	}
	if _, err := w.Seek(0, io.SeekStart); err != nil {
		return nil, errors.Join(err, w.Close())
	}
	return w, nil
}

// SetWatermarkFile 设置水印的相关参数
//
// 参数说明可参考 [Upload.SetWatermarkFS]
//
// NOTE: 该方法不是并发安全的。
func (u *Upload) SetWatermarkFile(path string, padding int, pos watermark.Pos) error {
	w, err := watermark.NewFromFile(path, watermark.WithPadding(padding), watermark.WithPosition(pos))
	if err == nil {
		u.SetWatermark(w)
	}
	return err
}

// SetWatermarkFS 设置水印的相关参数
//
// path 为水印文件的路径；
// padding 为水印在目标图像上的留白大小；
// pos 水印的位置；
//
// NOTE: 该方法不是并发安全的。
func (u *Upload) SetWatermarkFS(fs fs.FS, path string, padding int, pos watermark.Pos) error {
	w, err := watermark.NewFromFS(fs, path, watermark.WithPadding(padding), watermark.WithPosition(pos))
	if err == nil {
		u.SetWatermark(w)
	}
	return err
}

// SetWatermark 设置水印的相关参数
//
// 如果 w 为 nil，则表示取消水印
//
// NOTE: 该方法不是并发安全的。
func (u *Upload) SetWatermark(w *watermark.Watermark) { u.watermark = w }

// AllowWatermarkExts 允许的水印类型
func AllowWatermarkExts() []string { return watermark.AllowExts() }
