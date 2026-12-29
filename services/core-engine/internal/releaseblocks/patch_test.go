package releaseblocks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand"
	"testing"
)

func TestReleasePatch(t *testing.T) {
	data := make([]byte, 3<<20)
	rand.New(rand.NewSource(3)).Read(data)
	next := append([]byte("new headers"), data[:1<<20]...)
	next = append(next, data[1<<20+327:]...)
	next = append(next, 'x')
	sha := fmt.Sprintf("%x", sha256.Sum256(next))
	var patch, out bytes.Buffer
	if err := BuildPatch(data, next, &patch); err != nil {
		t.Fatal(err)
	}
	apply := func(ctx context.Context, base, raw []byte, w io.Writer) (int64, error) {
		return ApplyPatch(ctx, bytes.NewReader(base), int64(len(base)), bytes.NewReader(raw), w, sha, int64(len(next)))
	}
	raw := patch.Bytes()
	got, err := apply(t.Context(), data, raw, &out)
	if err != nil || !bytes.Equal(next, out.Bytes()) || got < int64(len(next)-4096) || len(raw) >= 4096 {
		t.Fatalf("failed round trip: %d %v", got, err)
	}
	wrong := bytes.Clone(data)
	wrong[100]++
	if _, err := apply(t.Context(), wrong, raw, io.Discard); err == nil {
		t.Fatal("accepted wrong base")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := apply(ctx, data, raw, io.Discard); err == nil {
		t.Fatal("cancel ignored")
	}
	for _, bad := range [][]byte{nil, raw[:HeaderSize], raw[:len(raw)-1], append(bytes.Clone(raw), 0)} {
		if _, err := apply(t.Context(), data, bad, io.Discard); err == nil {
			t.Fatal("accepted malformed input")
		}
	}
	for _, i := range []int{0, 9, 16, 25, 56, HeaderSize, HeaderSize + 4, HeaderSize + 8, len(raw) - 1} {
		bad := bytes.Clone(raw)
		bad[i] ^= 0x80
		if _, err := apply(t.Context(), data, bad, io.Discard); err == nil {
			t.Fatalf("corruption at %d ignored", i)
		}
	}
	for _, op := range [][2]int32{{-2, 1}, {0, 0}, {0, -1}, {0, 1 << 30}, {int32(len(data)), 1}} {
		var buf bytes.Buffer
		buf.Write(raw[:HeaderSize])
		binary.Write(&buf, binary.LittleEndian, op)
		if _, err := apply(t.Context(), data, buf.Bytes(), io.Discard); err == nil {
			t.Fatal("invalid op accepted")
		}
	}
	for _, version := range []string{"../6.1.2", "1.0.0/", "v1.0.0", "1..2", "", "1.0.0.exe"} {
		if FileName(version, sha) != "" {
			t.Fatalf("invalid path segment %q", version)
		}
	}
}
