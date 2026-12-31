// SPDX-FileCopyrightText: 2015-2026 caixw
//
// SPDX-License-Identifier: MIT

package upload

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/issue9/assert/v6"
	"github.com/issue9/watermark/v2"
)

var _ fs.FS = &Upload{}

func TestNew(t *testing.T) {
	a := assert.New(t, false)
	root, err := os.OpenRoot("./testdir")
	a.NotError(err).NotNil(root)

	s := NewLocalSaver(root, "", FilenameAI)
	a.NotNil(s)

	u := New(s, 10*1024, "gif", ".png", ".GIF")
	a.NotNil(u)
	// 自动转换成小写，且加上最前面的.符号
	a.Equal(u.exts, []string{".gif", ".png", ".gif"}).
		Equal(s.(*localSaver).root, root)

	a.PanicString(func() { New(nil, 10*1024) }, "saver 参数不能为 nil")
	a.PanicString(func() { New(s, 10*1024, "") }, "exts 参数不能是空字符串")
}

func TestUpload_isAllowExt(t *testing.T) {
	a := assert.New(t, false)
	root, err := os.OpenRoot("./testdir")
	a.NotError(err).NotNil(root)

	s := NewLocalSaver(root, "", FilenameAI)
	a.NotNil(s)

	u := New(s, 10*1024, "gif", ".png", ".GIF")
	a.NotError(err)

	a.True(u.isAllowExt(".gif"))
	a.True(u.isAllowExt(".png"))

	a.False(u.isAllowExt(".TXT"))
	a.False(u.isAllowExt(""))
	a.False(u.isAllowExt("png"))
	a.False(u.isAllowExt(".exe"))
}

func TestUpload_Do(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	data, err := os.ReadFile("./testdir/file.xml")
	a.NotError(err)
	filename := filepath.Join(dir, "file.xml")
	a.NotError(os.WriteFile(filename, data, 0o644))

	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "https://example.com", FilenameAI)
	a.NotNil(s)

	u := New(s, 10*1024, "xml")
	a.NotError(err)

	// 上传一次

	body, ct := formData(a, filename)
	r, err := http.NewRequest(http.MethodPost, "/upload", body)
	a.NotError(err).NotNil(r)
	r.Header.Add("content-type", ct)

	paths, err := u.Do("file", r)
	a.NotError(err).
		Length(paths, 1).
		Equal(paths[0], "https://example.com/file_1.xml")

	// 上传两次

	body, ct = formData(a, filename)
	r, err = http.NewRequest(http.MethodPost, "/upload", body)
	a.NotError(err).NotNil(r)
	r.Header.Add("content-type", ct)

	paths, err = u.Do("file", r)
	a.NotError(err).
		Length(paths, 1).
		Equal(paths[0], "https://example.com/file_2.xml")

	a.NotError(s.Delete(paths[0]))
}

func TestUpload_Do_WithWatermark(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "", FilenameAI)
	a.NotNil(s)

	wm, err := watermark.New(bytes.NewReader(newPNG(t, 8, 8, color.RGBA{R: 255, A: 255})), ".png")
	a.NotError(err).NotNil(wm)

	u := New(s, 10*1024*1024, ".png", ".xml")
	u.SetWatermark(wm)

	// 参考结果：在可写文件上调用 Mark，并按返回字节数截断。
	orig := newPNG(t, 32, 32, color.RGBA{B: 255, A: 255})
	want := watermarkReference(a, wm, orig)

	// 内存中的 multipart 文件也应能正常加水印，且输出与参考结果逐字节一致。
	t.Run("水印", func(t *testing.T) {
		body, ct := formDataBytes(a, "image.png", orig)
		r, err := http.NewRequest(http.MethodPost, "/upload", body)
		a.NotError(err).NotNil(r)
		r.Header.Set("Content-Type", ct)

		paths, err := u.Do("file", r)
		a.NotError(err).Length(paths, 1).Equal(paths[0], "image.png")
		got, err := os.ReadFile(filepath.Join(dir, "image.png"))
		a.NotError(err).Equal(got, want)
	})

	// 非水印支持的扩展名应跳过水印，内容保持不变。
	t.Run("普通文本", func(t *testing.T) {
		body, ct := formDataBytes(a, "note.xml", []byte("<note/>"))
		r, err := http.NewRequest(http.MethodPost, "/upload", body)
		a.NotError(err).NotNil(r)
		r.Header.Set("Content-Type", ct)

		paths, err := u.Do("file", r)
		a.NotError(err).Length(paths, 1).Equal(paths[0], "note.xml")
		got, err := os.ReadFile(filepath.Join(dir, "note.xml"))
		a.NotError(err).Equal(got, []byte("<note/>"))
	})
}

func formData(a *assert.Assertion, filename string) (*bytes.Buffer, string) {
	f, err := os.Open(filename)
	a.NotError(err).NotNil(f)
	defer f.Close()

	data, err := io.ReadAll(f)
	a.NotError(err).NotEmpty(data)
	return formDataBytes(a, filename, data)
}

func formDataBytes(a *assert.Assertion, filename string, data []byte) (*bytes.Buffer, string) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	fw, err := writer.CreateFormFile("file", filename)
	a.NotError(err).NotNil(fw)

	_, err = fw.Write(data)
	a.NotError(err)

	ct := writer.FormDataContentType()
	a.NotError(writer.Close()) // close writer before POST request

	return body, ct
}

func newPNG(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 超长文件名会让 fs.Stat 返回 ENAMETOOLONG，FilenameAI 不得因此死循环
func TestUpload_Do_LongFilename(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "", FilenameAI)
	a.NotNil(s)

	u := New(s, 10*1024, ".png")
	body, ct := formDataBytes(a, strings.Repeat("a", 300)+".png", []byte("x"))
	r, err := http.NewRequest(http.MethodPost, "/upload", body)
	a.NotError(err).NotNil(r)
	r.Header.Set("Content-Type", ct)

	_, err = u.Do("file", r)
	a.Error(err)
}

// 超出 maxSize 的请求应被 MaxBytesReader 截断并返回 ErrNotAllowSize
func TestUpload_Do_NotAllowSize(t *testing.T) {
	a := assert.New(t, false)
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir) // 隔离临时目录，验证超限文件未落盘

	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "", FilenameAI)
	u := New(s, 10, ".bin") // 仅允许 10 字节

	body, ct := formDataBytes(a, "big.bin", bytes.Repeat([]byte("x"), 2<<20))
	r, err := http.NewRequest(http.MethodPost, "/upload", body)
	a.NotError(err).NotNil(r)
	r.Header.Set("Content-Type", ct)

	paths, err := u.Do("file", r)
	a.ErrorIs(err, ErrNotAllowSize()).Empty(paths)

	entries, err := os.ReadDir(tmpDir)
	a.NotError(err).Empty(entries) // 请求体在解析阶段即被截断，未落盘
}

func TestUpload_Do_NotAllowExt(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "", FilenameAI)
	u := New(s, 10*1024, ".png")

	body, ct := formDataBytes(a, "a.exe", []byte("MZ"))
	r, err := http.NewRequest(http.MethodPost, "/upload", body)
	a.NotError(err).NotNil(r)
	r.Header.Set("Content-Type", ct)

	paths, err := u.Do("file", r)
	a.ErrorIs(err, ErrNotAllowExt()).Empty(paths)
}

// 多文件上传时部分失败：已成功的文件列表与错误同时返回；
// 普通表单字段填充 r.Form，非目标字段的文件被忽略。
func TestUpload_Do_Multiple(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "", FilenameAI)
	u := New(s, 10*1024, ".xml")

	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	a.NotError(mw.WriteField("title", "hello"))

	fw, err := mw.CreateFormFile("other", "ignored.xml")
	a.NotError(err)
	_, err = fw.Write([]byte("<ignored/>"))
	a.NotError(err)

	fw, err = mw.CreateFormFile("file", "a.xml")
	a.NotError(err)
	_, err = fw.Write([]byte("<a/>"))
	a.NotError(err)

	fw, err = mw.CreateFormFile("file", "b.exe")
	a.NotError(err)
	_, err = fw.Write([]byte("MZ"))
	a.NotError(err)

	a.NotError(mw.Close())

	r, err := http.NewRequest(http.MethodPost, "/upload", body)
	a.NotError(err).NotNil(r)
	r.Header.Set("Content-Type", mw.FormDataContentType())

	paths, err := u.Do("file", r)
	a.ErrorIs(err, ErrNotAllowExt()).Equal(paths, []string{"a.xml"})
	a.Equal(r.Form.Get("title"), "hello")

	// 非目标字段的文件未被保存
	_, err = os.Stat(filepath.Join(dir, "ignored.xml"))
	a.True(os.IsNotExist(err))
}

// 调用方已预先解析表单时仍能正常上传
func TestUpload_Do_PreParsed(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "", FilenameAI)
	u := New(s, 10*1024, ".xml")

	body, ct := formDataBytes(a, "a.xml", []byte("<a/>"))
	r, err := http.NewRequest(http.MethodPost, "/upload", body)
	a.NotError(err).NotNil(r)
	r.Header.Set("Content-Type", ct)
	a.NotError(r.ParseMultipartForm(10 * 1024))

	paths, err := u.Do("file", r)
	a.NotError(err).Equal(paths, []string{"a.xml"})
}

// origin 未加水印的原始图片
func watermarkReference(a *assert.Assertion, wm *watermark.Watermark, origin []byte) []byte {
	f, err := os.CreateTemp("", "watermark-ref-*")
	a.NotError(err).NotNil(f)
	defer os.Remove(f.Name())
	defer f.Close()

	_, err = f.Write(origin)
	a.NotError(err)
	n, err := wm.Mark(f, ".png")
	a.NotError(err)
	a.NotError(f.Truncate(n))
	_, err = f.Seek(0, io.SeekStart)
	a.NotError(err)

	want, err := io.ReadAll(f)
	a.NotError(err)
	return want
}
