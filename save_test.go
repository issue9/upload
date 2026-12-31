// SPDX-FileCopyrightText: 2024-2026 caixw
//
// SPDX-License-Identifier: MIT

package upload

import (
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

	f = FilenameAI(os.DirFS(dir), "testdir/file.xml", ".xml")
	a.Equal(f, "testdir/file_1.xml")
}
