package syncserver

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUIHasManagementActions(t *testing.T) {
	r := httptest.NewRecorder()
	NewStore().ui(r, httptest.NewRequest("GET", "/ui", nil))
	b := r.Body.String()
	for _, want := range []string{"/v1/sync/history", "/v1/sync/rollback", "/v1/sync/download", "wowsync delete --confirm DELETE", "冲突解决", "X-API-Key"} {
		if !strings.Contains(b, want) {
			t.Fatalf("missing %s", want)
		}
	}
}
