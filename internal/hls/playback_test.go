package hls

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexxIT/go2rtc/internal/mediaauth"
	"github.com/AlexxIT/go2rtc/pkg/mp4"
)

func TestPlaybackHLSSessionRequiresItsOwnLease(t *testing.T) {
	const token = "ef797356-0693-4548-a4d3-c7523ee16956"
	cons := mp4.NewConsumer(nil)
	external := NewSession(cons, token)
	internal := NewSession(cons, "")
	sessions[external.id] = external
	sessions[internal.id] = internal
	t.Cleanup(func() {
		delete(sessions, external.id)
		delete(sessions, internal.id)
	})

	for _, tc := range []struct {
		session  *Session
		token    string
		playback bool
		want     bool
	}{
		{external, token, true, true},
		{external, token, false, false},
		{external, "", true, false},
		{external, token[:len(token)-1] + "7", true, false},
		{internal, token, true, false},
		{internal, "", false, true},
	} {
		req := httptest.NewRequest("GET", "/api/hls/init.mp4?id="+tc.session.id, nil)
		req.Header.Set(mediaauth.Header, tc.token)
		if tc.playback {
			req = mediaauth.PlaybackRequest(req)
		}
		if got := sessionForRequest(req) != nil; got != tc.want {
			t.Errorf("session lookup = %t, want %t (playback=%t, external=%t)", got, tc.want, tc.playback, tc.session == external)
		}
	}
	if n := strings.Count(string(external.Playlist()), "&lease="+token); n != 3 {
		t.Errorf("expected a lease on all three media URLs, got %d", n)
	}
}
