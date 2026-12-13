package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AlexxIT/go2rtc/internal/mediaauth"
)

const exampleLease = "ef797356-0693-4548-a4d3-c7523ee16956"

func TestPlaybackEndpointIsIsolatedAndReadOnly(t *testing.T) {
	port := mediaauth.Port
	mediaauth.Port = 8080
	t.Cleanup(func() { mediaauth.Port = port })

	HandlePlayback("api/test-view", http.MethodPost, "src", nil, func(w http.ResponseWriter, r *http.Request) {
		if !mediaauth.IsPlayback(r) || r.Header.Get(mediaauth.Header) != exampleLease {
			t.Error("viewer request lost its lease")
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" ||
			r.Header.Get("X-LightNVR-Media-TLS") != "" || r.URL.Query().Has("lease") {
			t.Error("viewer credentials were retained in the downstream request")
		}
		w.WriteHeader(http.StatusNoContent)
	})

	for _, tc := range []struct {
		method, path, authorization string
		status                      int
	}{
		{"POST", "/go2rtc-playback/api/test-view?src=camera", "Bearer " + exampleLease, http.StatusNoContent},
		{"POST", "/go2rtc-playback/api/test-view?src=camera&lease=" + exampleLease, "", http.StatusNoContent},
		{"POST", "/go2rtc-playback/api/test-view?src=camera", "", http.StatusUnauthorized},
		{"POST", "/go2rtc-playback/api/test-view?src=camera&dst=other", "Bearer " + exampleLease, http.StatusBadRequest},
		{"POST", "/go2rtc-playback/api/test-view?src=camera&src=other", "Bearer " + exampleLease, http.StatusBadRequest},
		{"POST", "/go2rtc-playback/api/streams?src=camera", "Bearer " + exampleLease, http.StatusNotFound},
		{"DELETE", "/go2rtc-playback/api/test-view?src=camera", "Bearer " + exampleLease, http.StatusMethodNotAllowed},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", tc.authorization)
		r.Header.Set("Cookie", "session=private")
		r.Header.Set(mediaauth.Header, "untrusted")
		r.Header.Set("X-LightNVR-Media-TLS", "1")
		w := httptest.NewRecorder()
		playback.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, r.URL.Path, w.Code, tc.status)
		}
	}
}
