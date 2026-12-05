package tools

import "strings"

const bashOutputLimit = 16 * 1024

type outputBuffer struct {
	data    [bashOutputLimit]byte
	start   int
	size    int
	dropped int64
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n >= len(b.data) {
		b.dropped += int64(b.size + n - len(b.data))
		copy(b.data[:], p[n-len(b.data):])
		b.start = 0
		b.size = len(b.data)
		return n, nil
	}

	end := (b.start + b.size) % len(b.data)
	copied := copy(b.data[end:], p)
	copy(b.data[:], p[copied:])
	overflow := max(0, b.size+n-len(b.data))
	b.start = (b.start + overflow) % len(b.data)
	b.size = min(len(b.data), b.size+n)
	b.dropped += int64(overflow)
	return n, nil
}

func (b *outputBuffer) String() string {
	data := make([]byte, b.size)
	copied := copy(data, b.data[b.start:min(len(b.data), b.start+b.size)])
	copy(data[copied:], b.data[:b.size-copied])
	return strings.ToValidUTF8(string(data), "�")
}
