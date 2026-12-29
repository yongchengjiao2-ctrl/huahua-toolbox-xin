package releaseblocks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Patches are transport data only. No paths or executable commands. A sequence
// of (old offset, length) copies old bytes, or reads literals when offset == -1.
// The client pins the complete output to the independently checked release.
const (
	magic        = "HHDELTA1"
	MaxInstaller = 512 << 20
	MaxOps       = 1 << 20
	HeaderSize   = 8 + 8 + 8 + 32 + 32
)

var versionPattern = regexp.MustCompile(`^[0-9]{1,8}\.[0-9]{1,8}\.[0-9]{1,8}$`)
var invalidPatch = errors.New("差量包无效")

type Header struct {
	Magic            [8]byte
	OldSize, NewSize int64
	OldHash, NewHash [32]byte
}

func FileName(from, sha string) string {
	if !versionPattern.MatchString(from) || len(sha) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return ""
	}
	return from + "-" + strings.ToLower(sha) + ".hhd"
}

func ReadHeader(r io.Reader, sha string, size int64) (Header, error) {
	var h Header
	if binary.Read(r, binary.LittleEndian, &h) != nil || string(h.Magic[:]) != magic ||
		h.OldSize <= 0 || h.OldSize > MaxInstaller || h.NewSize != size || size <= 0 ||
		size > MaxInstaller || !strings.EqualFold(hex.EncodeToString(h.NewHash[:]), sha) {
		return Header{}, invalidPatch
	}
	return h, nil
}

// BuildPatch runs at packaging time. Index a small prefix of each aligned KiB,
// verify a full block before accepting a hit, then extend the match both ways.
func BuildPatch(old, next []byte, w io.Writer) error {
	if len(old) == 0 || len(next) == 0 || len(old) > MaxInstaller || len(next) > MaxInstaller {
		return invalidPatch
	}
	h := Header{[8]byte([]byte(magic)), int64(len(old)), int64(len(next)), sha256.Sum256(old), sha256.Sum256(next)}
	if err := binary.Write(w, binary.LittleEndian, h); err != nil {
		return err
	}
	const block = 1024
	index := make(map[[16]byte]int, len(old)/block)
	for i := 0; i+block <= len(old); i += block {
		index[[16]byte(old[i:])] = i
	}
	emit := func(start, n int) error {
		return binary.Write(w, binary.LittleEndian, [2]int32{int32(start), int32(n)})
	}
	literal := func(b []byte) error {
		if len(b) == 0 {
			return nil
		}
		if err := emit(-1, len(b)); err != nil {
			return err
		}
		_, err := w.Write(b)
		return err
	}
	pos := 0
	for i := 0; i+block <= len(next); {
		j, ok := index[[16]byte(next[i:])]
		if !ok || !bytes.Equal(old[j:j+block], next[i:i+block]) {
			i++
			continue
		}
		n := block
		for i > pos && j > 0 && next[i-1] == old[j-1] {
			i--
			j--
			n++
		}
		for j+n < len(old) && i+n < len(next) && old[j+n] == next[i+n] {
			n++
		}
		if err := literal(next[pos:i]); err != nil {
			return err
		}
		if err := emit(j, n); err != nil {
			return err
		}
		i += n
		pos = i
	}
	return literal(next[pos:])
}

// ApplyPatch streams from a previously downloaded patch into a temporary file.
// Validate the base before writing, and verify the entire result before use.
func ApplyPatch(ctx context.Context, old io.ReaderAt, oldSize int64, patch io.Reader, out io.Writer, sha string, size int64) (int64, error) {
	h, err := ReadHeader(patch, sha, size)
	if err != nil || oldSize != h.OldSize {
		return 0, invalidPatch
	}
	buf := make([]byte, 128<<10)
	copyN := func(dst io.Writer, src io.Reader, n int64) error {
		for n > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			k := min(n, int64(len(buf)))
			if _, err := io.ReadFull(src, buf[:k]); err != nil {
				return err
			}
			if written, err := dst.Write(buf[:k]); err != nil {
				return err
			} else if int64(written) != k {
				return io.ErrShortWrite
			}
			n -= k
		}
		return nil
	}
	base := sha256.New()
	if err := copyN(base, io.NewSectionReader(old, 0, oldSize), oldSize); err != nil {
		return 0, err
	}
	if !bytes.Equal(base.Sum(nil), h.OldHash[:]) {
		return 0, fmt.Errorf("%w: 本机旧包不匹配", invalidPatch)
	}
	hash := sha256.New()
	dst := io.MultiWriter(out, hash)
	var reused, written int64
	for ops := 0; written < size; ops++ {
		var op [2]int32
		if ops >= MaxOps || binary.Read(patch, binary.LittleEndian, &op) != nil {
			return 0, invalidPatch
		}
		pos, n := int64(op[0]), int64(op[1])
		if pos < -1 || n <= 0 || n > size-written {
			return 0, invalidPatch
		}
		src := patch
		if pos >= 0 {
			if pos+n > oldSize {
				return 0, invalidPatch
			}
			src = io.NewSectionReader(old, pos, n)
			reused += n
		}
		if err := copyN(dst, src, n); err != nil {
			return 0, err
		}
		written += n
	}
	if n, err := patch.Read(buf[:1]); n != 0 || err != io.EOF || !bytes.Equal(hash.Sum(nil), h.NewHash[:]) {
		return 0, invalidPatch
	}
	return reused, nil
}
