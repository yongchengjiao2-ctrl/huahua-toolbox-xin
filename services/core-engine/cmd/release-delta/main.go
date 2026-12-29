// Command release-delta creates and verifies a sidecar in the release-deltas directory.
// Usage: release-delta <previous version> <previous setup.exe> <new setup.exe> <output directory>
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"huahua-toolbox/core-engine/internal/releaseblocks"
)

func readSetup(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() < 2 || fi.Size() > releaseblocks.MaxInstaller {
		return nil, fmt.Errorf("invalid installer size")
	}
	b, err := os.ReadFile(path)
	if err == nil && !bytes.HasPrefix(b, []byte("MZ")) {
		return nil, fmt.Errorf("not a Windows installer")
	}
	return b, err
}

func run(args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("usage: release-delta <previous version> <previous setup.exe> <new setup.exe> <output directory>")
	}
	old, err := readSetup(args[1])
	if err != nil {
		return err
	}
	next, err := readSetup(args[2])
	if err != nil {
		return err
	}
	sha := fmt.Sprintf("%x", sha256.Sum256(next))
	name := releaseblocks.FileName(args[0], sha)
	if name == "" {
		return fmt.Errorf("invalid previous version")
	}
	if err := os.MkdirAll(args[3], 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(args[3], ".building-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	w := bufio.NewWriter(f)
	if err := releaseblocks.BuildPatch(old, next, w); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	n, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	sum := sha256.New()
	reused, err := releaseblocks.ApplyPatch(context.Background(), bytes.NewReader(old), int64(len(old)), bufio.NewReader(io.TeeReader(f, sum)), io.Discard, sha, int64(len(next)))
	if err != nil {
		return err
	}
	if n >= int64(len(next))*9/10 {
		return fmt.Errorf("less than 10%% savings, use full package")
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(args[3], name)); err != nil {
		return err
	}
	fmt.Printf("file=%s bytes=%d full=%d reused=%d sha256=%x\n", name, n, len(next), reused, sum.Sum(nil))
	return nil
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
