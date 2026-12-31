// SPDX-FileCopyrightText: 2024-2026 caixw
//
// SPDX-License-Identifier: MIT

package upload

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/issue9/assert/v6"
)

var (
	_ Saver   = &localSaver{}
	_ Deleter = &localSaver{}
)

func TestFilenameAI(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	sub := filepath.Join(dir, "testdir")
	a.NotError(os.MkdirAll(sub, 0o755))
	a.NotError(os.WriteFile(filepath.Join(sub, "file.xml"), []byte("file"), 0o644))

	f := FilenameAI(os.DirFS(dir), "abc", "")
	a.Equal(f, "abc")

	f = FilenameAI(os.DirFS(dir), "testdir/file", ".xml")
	a.Equal(f, "testdir/file_1.xml")
}

// statErrFS 让 Stat 恒返回指定错误，用于模拟 Stat 失败（非 os.ErrNotExist）
type statErrFS struct{ err error }

func (f statErrFS) Open(string) (fs.File, error) { return nil, f.err }
func (f statErrFS) Stat(string) (fs.FileInfo, error) {
	return nil, f.err
}

func TestFilenameAI_StatError(t *testing.T) {
	a := assert.New(t, false)

	// Stat 返回非 os.ErrNotExist 的错误时不得死循环，应直接返回当前名字交由 Create 报错。
	a.Equal(FilenameAI(statErrFS{err: fs.ErrPermission}, "base", ".png"), "base.png")
}

func TestLocalSaver_Delete(t *testing.T) {
	a := assert.New(t, false)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	a.NotError(err).NotNil(root)
	defer root.Close()

	s := NewLocalSaver(root, "https://example.com", FilenameAI)
	f := newWriter()
	defer f.Close()
	_, err = f.Write([]byte("<a/>"))
	a.NotError(err)
	_, err = f.Seek(0, io.SeekStart)
	a.NotError(err)

	p, err := s.Save(f, "a", ".xml")
	a.NotError(err).Equal(p, "https://example.com/a.xml")

	a.NotError(s.Delete(p))
	_, err = s.Open("a.xml")
	a.Error(err)
}
