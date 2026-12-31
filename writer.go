// SPDX-FileCopyrightText: 2026 caixw
//
// SPDX-License-Identifier: MIT

package upload

import (
	"io"
	"mime/multipart"
	"sync"
	"sync/atomic"
)

// 超过该容量的缓冲区不再放回池中，避免缓存过大的内存块。
const maxPooledRWSSize = 16 << 20

// 水印写入时要求的最低接口
type writer interface {
	multipart.File
	io.ReadWriteSeeker
	Truncate(int64) error
}

var writerPool = sync.Pool{
	New: func() any { return &writerImpl{} },
}

func newWriter() *writerImpl {
	return writerPool.Get().(*writerImpl).Reset()
}

// writerImpl 在字节切片上实现 [multipart.File] 与 [io.Writer]，
// 通过 [Reset] 复用底层数组，通过 [Close] 将缓冲区归还池中。
type writerImpl struct {
	data   []byte
	pos    int64
	closed atomic.Bool
}

func (r *writerImpl) Reset() *writerImpl {
	r.reset()
	r.closed.Store(false)
	return r
}

func (r *writerImpl) reset() {
	r.data = r.data[:0]
	r.pos = 0
}

// Close 将缓冲区归还池中
//
// 超过 [maxPooledRWSSize] 的则直接丢弃。
// 是幂等的，重复调用不会重复归还；调用后不得再读写该对象。
func (r *writerImpl) Close() error {
	if !r.closed.CompareAndSwap(false, true) {
		return nil
	}

	r.reset()
	if cap(r.data) <= maxPooledRWSSize {
		writerPool.Put(r)
	}
	return nil
}

func (r *writerImpl) Read(p []byte) (int, error) {
	if r.pos >= int64(len(r.data)) {
		return 0, io.EOF
	}

	n := copy(p, r.data[r.pos:])
	r.pos += int64(n)
	return n, nil
}

func (r *writerImpl) ReadAt(p []byte, offset int64) (int, error) {
	if offset < 0 {
		panic("参数 offset 不能为负数")
	}

	if offset >= int64(len(r.data)) {
		return 0, io.EOF
	}

	n := copy(p, r.data[offset:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (r *writerImpl) Write(p []byte) (int, error) {
	end := r.pos + int64(len(p))
	if end > int64(len(r.data)) {
		newCap := max(int64(cap(r.data))*2, end)
		grown := make([]byte, end, newCap)
		copy(grown, r.data)
		r.data = grown
	}

	n := copy(r.data[r.pos:], p)
	r.pos += int64(n)
	return n, nil
}

func (r *writerImpl) Seek(offset int64, whence int) (int64, error) {
	var pos int64
	switch whence {
	case io.SeekStart:
		pos = offset
	case io.SeekCurrent:
		pos = r.pos + offset
	case io.SeekEnd:
		pos = int64(len(r.data)) + offset
	default:
		panic("无效的参数 whence") // 属于代码性错误，直接 panic。
	}

	if pos < 0 {
		panic("pos 不可能为负数")
	}

	r.pos = pos
	return pos, nil
}

func (r *writerImpl) Truncate(n int64) error {
	if n < 0 {
		panic("参数 n 不能为负数")
	}

	size := int(n)
	if size <= len(r.data) {
		r.data = r.data[:size]
		return nil
	}

	if size > cap(r.data) {
		grown := make([]byte, size)
		copy(grown, r.data)
		r.data = grown
		return nil
	}

	old := len(r.data)
	r.data = r.data[:size]
	clear(r.data[old:])
	return nil
}
