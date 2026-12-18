// Package releaseblocks identifies reusable spans of an older, locally cached installer.
package releaseblocks

import (
	"crypto/sha256"
	"fmt"
	"io"
)

type Block struct {
	Size int
	Hash string
}

const Max = 2 << 20

// A rolling boundary keeps large unchanged regions reusable even after insertions.
func Index(r io.Reader) ([]Block, error) {
	var blocks []Block
	buf := make([]byte, 128<<10)
	h := sha256.New()
	var gear uint64
	size := 0
	flush := func() {
		blocks = append(blocks, Block{size, fmt.Sprintf("%x", h.Sum(nil))})
		size = 0
		gear = 0
		h.Reset()
	}
	for {
		n, e := r.Read(buf)
		start := 0
		for i, b := range buf[:n] {
			gear = gear<<1 + (uint64(b)+1)*0x9e3779b97f4a7c15
			size++
			if size >= Max || size >= 256<<10 && gear>>45 == 0 {
				h.Write(buf[start : i+1])
				start = i + 1
				flush()
			}
		}
		h.Write(buf[start:n])
		if e == io.EOF {
			if size > 0 {
				flush()
			}
			return blocks, nil
		}
		if e != nil {
			return nil, e
		}
	}
}
