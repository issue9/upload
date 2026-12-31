// SPDX-FileCopyrightText: 2026 caixw
//
// SPDX-License-Identifier: MIT

package upload

import (
	"io"
	"os"
	"testing"

	"github.com/issue9/assert/v6"
)

var (
	_ writer = &writerImpl{}
	_ writer = &os.File{} // 要保证 os.File 也实现了 writer
)

func TestReadWriteSeeker(t *testing.T) {
	a := assert.New(t, false)
	r := &writerImpl{}

	_, err := r.Write([]byte("hello"))
	a.NotError(err)
	_, err = r.Write([]byte(" world"))
	a.NotError(err)
	a.Equal(string(r.data), "hello world").Equal(r.pos, int64(11))

	// SeekStart
	pos, err := r.Seek(6, io.SeekStart)
	a.NotError(err).Equal(pos, int64(6))
	buf := make([]byte, 5)
	n, err := r.Read(buf)
	a.NotError(err).Equal(n, 5).Equal(string(buf), "world")

	// SeekCurrent
	pos, err = r.Seek(-11, io.SeekCurrent)
	a.NotError(err).Equal(pos, int64(0))
	n, err = r.Read(buf)
	a.NotError(err).Equal(n, 5).Equal(string(buf), "hello")

	// SeekEnd
	pos, err = r.Seek(-5, io.SeekEnd)
	a.NotError(err).Equal(pos, int64(6))
	_, err = r.Read(buf)
	a.NotError(err).Equal(string(buf), "world")

	// EOF
	_, err = r.Seek(0, io.SeekEnd)
	a.NotError(err)
	n, err = r.Read(buf)
	a.Equal(n, 0).True(err == io.EOF)

	// 非法 whence 与负位置
	a.PanicString(func() { r.Seek(0, -1) }, "无效的参数 whence")
	a.PanicString(func() { r.Seek(-1, io.SeekStart) }, "pos 不可能为负数")

	// 覆盖写并截断语义由调用方按返回字节数控制
	_, err = r.Seek(0, io.SeekStart)
	a.NotError(err)
	_, err = r.Write([]byte("hi"))
	a.NotError(err)
	a.Equal(string(r.data), "hillo world")

	// Reset 后内容与位置归零，但保留底层数组容量
	capBefore := cap(r.data)
	a.Equal(r.Reset(), r).Equal(len(r.data), 0).Equal(r.pos, int64(0))
	a.Equal(cap(r.data), capBefore)
}

func TestReadWriteSeekerPool(t *testing.T) {
	a := assert.New(t, false)

	// 池中取出的对象必然是干净的
	for range 10 {
		r := newWriter()
		a.Equal(len(r.data), 0).Equal(r.pos, int64(0))
		_, err := r.Write([]byte("some content"))
		a.NotError(err)
		a.NotError(r.Close())
		a.Equal(len(r.data), 0).Equal(r.pos, int64(0))
		// 重复 Close 幂等
		a.NotError(r.Close())
	}
}

func TestReadWriteSeeker_ReadAt(t *testing.T) {
	a := assert.New(t, false)
	r := newWriter()
	_, err := r.Write([]byte("abcdef"))
	a.NotError(err)
	_, err = r.Seek(2, io.SeekStart)
	a.NotError(err)

	// ReadAt 从绝对偏移读取，不改变 pos
	buf := make([]byte, 3)
	n, err := r.ReadAt(buf, 1)
	a.NotError(err).Equal(n, 3).Equal(string(buf), "bcd").Equal(r.pos, int64(2))

	// 读取到末尾时返回 io.EOF
	n, err = r.ReadAt(buf, 4)
	a.Equal(n, 2).True(err == io.EOF).Equal(string(buf[:2]), "ef").Equal(r.pos, int64(2))
	n, err = r.ReadAt(buf, 6)
	a.Equal(n, 0).True(err == io.EOF)

	// 负偏移
	a.PanicString(func() { _, err = r.ReadAt(buf, -1) }, "参数 offset 不能为负数")

	a.NotError(r.Close())
}

func TestReadWriteSeeker_Truncate(t *testing.T) {
	a := assert.New(t, false)
	r := &writerImpl{}
	_, err := r.Write([]byte("hello world"))
	a.NotError(err)
	_, err = r.Seek(3, io.SeekStart)
	a.NotError(err)

	// 缩短：丢弃尾部字节，pos 不变
	a.NotError(r.Truncate(5))
	a.Equal(string(r.data), "hello").Equal(r.pos, int64(3))

	// 扩展到 cap 之内：以零字节填充
	capBefore := cap(r.data)
	a.NotError(r.Truncate(int64(capBefore)))
	a.Equal(len(r.data), capBefore).Equal(r.pos, int64(3))
	a.Equal(r.data[5:], make([]byte, capBefore-5))

	// 扩展到 cap 之外：重新分配并保留已有内容
	a.NotError(r.Truncate(int64(capBefore) + 10))
	a.Equal(len(r.data), capBefore+10).Equal(string(r.data[:5]), "hello")
	a.Equal(r.data[5:], make([]byte, capBefore+10-5))

	// 负长度
	a.PanicString(func() { r.Truncate(-1) }, "参数 n 不能为负数")
}

func TestReadWriteSeeker_Close(t *testing.T) {
	a := assert.New(t, false)
	r := newWriter()
	_, err := r.Write([]byte("data"))
	a.NotError(err)

	a.NotError(r.Close())
	a.True(r.closed.Load())
	a.Equal(len(r.data), 0).Equal(r.pos, int64(0))

	// 重复 Close 不再次归还，避免池中同一对象被重复取出
	a.NotError(r.Close())
	a.True(r.closed.Load())
}
