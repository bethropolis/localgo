package storage

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestReserveDuplicateFilename_Concurrent(t *testing.T) {
	dir := t.TempDir()
	const n = 20

	var wg sync.WaitGroup
	results := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := ReserveDuplicateFilename(dir, "image.jpg")
			if err != nil {
				t.Errorf("ReserveDuplicateFilename: %v", err)
				return
			}
			results <- p
		}()
	}
	wg.Wait()
	close(results)

	seen := make(map[string]bool)
	for p := range results {
		if seen[p] {
			t.Errorf("duplicate reserved path: %s", p)
		}
		seen[p] = true
	}
	if len(seen) != n {
		t.Errorf("reserved %d unique paths, want %d", len(seen), n)
	}
}

func TestSaveStreamToFile_ConcurrentSameDestination(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "out.bin")

	payloadA := bytes.Repeat([]byte("A"), 1<<20)
	payloadB := bytes.Repeat([]byte("B"), 1<<20)

	var wg sync.WaitGroup
	for _, payload := range [][]byte{payloadA, payloadB} {
		wg.Add(1)
		go func(b []byte) {
			defer wg.Done()
			if err := SaveStreamToFile(bytes.NewReader(b), dest, nil); err != nil {
				t.Errorf("SaveStreamToFile: %v", err)
			}
		}(payload)
	}
	wg.Wait()

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if !bytes.Equal(got, payloadA) && !bytes.Equal(got, payloadB) {
		t.Fatalf("destination corrupted: len=%d, first=%q", len(got), got[:min(8, len(got))])
	}
}
