package workflows

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetNodeStateSizeLimit(t *testing.T) {
	size := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"state":"` + strings.Repeat("a", size) + `"}`))
	}))
	defer srv.Close()

	size = 2 << 20 // früher abgeschnitten und verworfen
	if blob, err := getNodeState(context.Background(), srv.Client(), srv.URL); err != nil || len(blob) < size {
		t.Fatalf("2 MiB: len=%d err=%v", len(blob), err)
	}
	size = maxRoleStateBytes
	if _, err := getNodeState(context.Background(), srv.Client(), srv.URL); !errors.Is(err, errStateTooLarge) {
		t.Fatalf("über der Grenze: err=%v", err)
	}
}
