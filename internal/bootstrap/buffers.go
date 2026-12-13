package bootstrap

import "sync"

const (
	maxPooledBufferBytes = 1 << 21
	maxPooledBuffers     = 256
)

var bufferFree = struct {
	sync.Mutex
	items [][]byte
}{}

func borrowBytes(size int) []byte {
	if size <= 0 {
		return nil
	}
	bufferFree.Lock()
	if count := len(bufferFree.items); count > 0 {
		buffer := bufferFree.items[count-1]
		bufferFree.items = bufferFree.items[:count-1]
		bufferFree.Unlock()
		if cap(buffer) >= size {
			return buffer[:size]
		}
		return make([]byte, size)
	}
	bufferFree.Unlock()
	return make([]byte, size)
}

func releaseBytes(buffer []byte) {
	if buffer == nil {
		return
	}
	size := cap(buffer)
	if size == 0 || size > maxPooledBufferBytes {
		return
	}
	clear(buffer[:size])
	bufferFree.Lock()
	if len(bufferFree.items) < maxPooledBuffers {
		bufferFree.items = append(bufferFree.items, buffer)
	}
	bufferFree.Unlock()
}
