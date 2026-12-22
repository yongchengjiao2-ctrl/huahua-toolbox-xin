//go:build r17stress

package catalog

import (
	"sync"
	"testing"
)

func TestR1708OpenShared(t *testing.T) {
	dir := t.TempDir()
	r, err := OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			b, err := OpenRegistry(dir)
			if err != nil {
				t.Errorf("reopen: %v", err)
				return
			}
			defer b.Close()
			if rows, err := b.List("cut", false); err != nil || len(rows) != 1 {
				t.Errorf("list %d %v", len(rows), err)
			}
		}()
	}
	close(start)
	wg.Wait()
}
