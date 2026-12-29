package cluster

import (
	"testing"
	"time"

	"github.com/hashicorp/raft"
)

func TestTrackMemberReportsOnlyChangesAfterGrace(t *testing.T) {
	lost := map[string]bool{}
	var got []string
	report := func(id string, l bool) {
		if l {
			got = append(got, "lost "+id)
		} else {
			got = append(got, "back "+id)
		}
	}
	now := time.Now()
	failed := func(age time.Duration) raft.FailedHeartbeatObservation {
		return raft.FailedHeartbeatObservation{PeerID: "b", LastContact: now.Add(-age)}
	}
	for _, d := range []any{failed(time.Second), failed(11 * time.Second), failed(20 * time.Second),
		raft.ResumedHeartbeatObservation{PeerID: "b"}, raft.ResumedHeartbeatObservation{PeerID: "b"},
		failed(11 * time.Second), raft.LeaderObservation{}, failed(12 * time.Second)} {
		trackMember(lost, d, 10*time.Second, now, report)
	}
	want := []string{"lost b", "back b", "lost b", "lost b"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
