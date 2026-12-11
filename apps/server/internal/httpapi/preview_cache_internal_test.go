package httpapi

import (
	"fmt"
	"testing"
	"time"
)

func TestDevicePreviewCache_BoundedEviction(t *testing.T) {
	c := newDevicePreviewCache()
	baseMs := int64(1_700_000_000_000)

	// 1. Insert 600 fresh entries (< 12s TTL) -> oldest entries must be evicted to maintain maxPreviewCacheEntries (512).
	totalInserts := maxPreviewCacheEntries + 88
	for i := 0; i < totalInserts; i++ {
		serial := fmt.Sprintf("DEV-%04d", i)
		c.put("default", serial, []byte{0xff, 0xd8, 0xff, byte(i)}, "image/jpeg", baseMs+int64(i))
	}

	c.mu.Lock()
	gotLen := len(c.entries)
	c.mu.Unlock()
	if gotLen != maxPreviewCacheEntries {
		t.Fatalf("expected bounded preview cache length %d, got %d", maxPreviewCacheEntries, gotLen)
	}

	// Oldest entry DEV-0000 must have been evicted, while newest entry must still exist!
	if _, _, ok := c.get("default", "DEV-0000", baseMs+int64(totalInserts), time.Hour); ok {
		t.Fatal("expected oldest preview cache entry DEV-0000 to be evicted")
	}
	newestSerial := fmt.Sprintf("DEV-%04d", totalInserts-1)
	if _, _, ok := c.get("default", newestSerial, baseMs+int64(totalInserts), time.Hour); !ok {
		t.Fatalf("expected newest preview cache entry %s to remain cached", newestSerial)
	}

	// 2. Inserting a new entry after previewCacheTTL sweeps all expired entries automatically.
	afterTTL := baseMs + int64(totalInserts) + previewCacheTTL.Milliseconds() + 1000
	c.put("default", "DEV-AFTER-TTL", []byte{0xff, 0xd8, 0xff, 0x01}, "image/jpeg", afterTTL)
	c.mu.Lock()
	afterSweepLen := len(c.entries)
	c.mu.Unlock()
	if afterSweepLen != 1 {
		t.Fatalf("expected expired entries purged leaving 1 fresh entry, got %d", afterSweepLen)
	}
}
