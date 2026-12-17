package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCacheMetrics(t *testing.T) {
	m := NewCache()
	m.Lookup("report", "miss")
	m.Lookup("report", "hit")
	m.Lookup("report", "hit")
	m.Lookup("budgets", "error")
	m.Operation("budgets", "get", 150*time.Millisecond, true)
	m.Operation("report", "get", time.Millisecond, false)
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, line := range []string{
		`cashcraft_cache_lookups_total{cache="report",result="hit"} 2`,
		`cashcraft_cache_lookups_total{cache="report",result="miss"} 1`,
		`cashcraft_cache_lookups_total{cache="budgets",result="error"} 1`,
		`cashcraft_cache_errors_total{cache="budgets",operation="get"} 1`,
		`cashcraft_cache_operation_duration_seconds_count{cache="budgets",operation="get"} 1`,
	} {
		if !strings.Contains(w.Body.String(), line) {
			t.Errorf("missing metric %s", line)
		}
	}
	if strings.Contains(w.Body.String(), "user_id") || strings.Contains(w.Body.String(), "key=") {
		t.Fatal("unbounded metric labels")
	}
}
