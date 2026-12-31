package cache

import (
	"testing"
	"time"
)

func TestExpiry(t *testing.T) {
	now := time.Now()
	c := New[string, int](10)
	c.now = func() time.Time { return now }
	c.Set("a", 1, time.Minute)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatal("expected a hit")
	}
	now = now.Add(time.Minute)
	if _, ok := c.Get("a"); ok {
		t.Error("expected the entry to expire")
	}
	if len(c.items) != 0 {
		t.Error("expired entry was not removed")
	}
}

func TestEvictsLeastRecentlyUsed(t *testing.T) {
	c := New[string, int](2)
	c.Set("a", 1, time.Minute)
	c.Set("b", 2, time.Minute)
	c.Get("a")
	c.Set("c", 3, time.Minute)
	if _, ok := c.Get("b"); ok {
		t.Error("b should have been evicted")
	}
	if _, ok := c.Get("a"); !ok {
		t.Error("a should have been kept")
	}
}
