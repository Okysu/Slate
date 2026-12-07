package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeAndHistoryRoundTrip(t *testing.T) {
	line, err := FormatHistoryLine(HistoryRecord{
		Time:      "2026-12-07T10:00:00+08:00",
		Publisher: "张三\n<zhangsan@corp.com>\t;rm -rf /",
		Action:    "release",
		Tag:       "v1.2.3",
		SHA:       "abcdef123456",
		Result:    "success",
	})
	if err != nil {
		t.Fatalf("FormatHistoryLine failed: %v", err)
	}
	if strings.Contains(line, "\n") || strings.Contains(line, ";") {
		t.Fatalf("unsafe characters leaked into history line: %q", line)
	}
	recs := ParseHistoryLog(line + "\n")
	if len(recs) != 1 {
		t.Fatalf("expected 1 record, got %d", len(recs))
	}
	if recs[0].Tag != "v1.2.3" || recs[0].Result != "success" || !strings.Contains(recs[0].Publisher, "张三") {
		t.Fatalf("unexpected parsed record: %+v", recs[0])
	}
}

func TestStatusCacheContainsNoOriginOrSecrets(t *testing.T) {
	p := filepath.Join(t.TempDir(), "status-cache.json")
	sc, err := LoadStatusCache(p)
	if err != nil {
		t.Fatal(err)
	}
	k := CacheKey("prod", "robot-a1", "deploy@10.1.0.11", "/srv/app")
	sc.Set(k, CachedStatus{Target: "robot-a1", Env: "prod", Network: "lab-a", Tag: "v1.0.0", SHA: "1234567890ab"})
	if err := sc.Save(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "origin") || strings.Contains(text, "token") || strings.Contains(text, "PRIVATE KEY") {
		t.Fatalf("cache should not contain origin or secret data: %s", text)
	}
	if err := ClearStatusCache(p); err != nil {
		t.Fatal(err)
	}
	sc2, _ := LoadStatusCache(p)
	if _, ok := sc2.Get(k); ok {
		t.Fatal("expected cache to be empty after clear")
	}
}
