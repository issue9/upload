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
	"sync"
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

// 并发设置水印与上传不得产生数据竞争
func TestUpload_SetWatermarkConcurrent(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "", FilenameAI)
	wm, err := watermark.New(bytes.NewReader(newPNG(t, 8, 8, color.RGBA{R: 255, A: 255})), ".png")
	a.NotError(err).NotNil(wm)

	u := New(s, 10*1024, ".png")
	orig := newPNG(t, 16, 16, color.RGBA{B: 255, A: 255})
	body, ct := formDataBytes(a, "a.png", orig)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 50 {
			u.SetWatermark(wm)
			u.SetWatermark(nil)
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			r, err := http.NewRequest(http.MethodPost, "/upload", bytes.NewReader(body.Bytes()))
			if err != nil {
				t.Error(err)
				return
			}
			r.Header.Set("Content-Type", ct)
			if paths, err := u.Do("file", r); err != nil || len(paths) != 1 {
				t.Errorf("Do() = %v, %v", paths, err)
				return
			}
		}
	}()
	wg.Wait()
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
