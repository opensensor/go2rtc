package api

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/AlexxIT/go2rtc/internal/mediaauth"
)

var playback = http.NewServeMux()

const playbackPrefix = "/go2rtc-playback/"

var playbackAddress string

func StartPlayback() {
	if playbackAddress != "" {
		go listenPlayback(playbackAddress)
	}
}

func listenPlayback(address string) {
	ln, err := mediaauth.ListenPlayback(address)
	if err != nil {
		log.Error().Err(err).Msg("[api] playback listen")
		return
	}
	log.Info().Str("addr", address).Msg("[api] playback listen")
	server := &http.Server{Handler: playback, ReadHeaderTimeout: 5 * time.Second}
	if err := server.Serve(ln); err != http.ErrServerClosed {
		log.Error().Err(err).Msg("[api] playback serve")
	}
}

// HandlePlayback registers only the media endpoints needed by viewers.
// No administrative handlers or static files share this listener.
func HandlePlayback(path, method, required string, options []string, handler http.HandlerFunc) {
	playback.HandleFunc(method+" "+playbackPrefix+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != method || r.URL.EscapedPath() != playbackPrefix+path {
			http.NotFound(w, r)
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || q.Get(required) == "" {
			http.Error(w, "Invalid playback query", http.StatusBadRequest)
			return
		}
		for key, values := range q {
			if len(values) != 1 || (key != required && key != "lease" && !slices.Contains(options, key)) {
				http.Error(w, "Invalid playback query", http.StatusBadRequest)
				return
			}
		}
		token := q.Get("lease")
		if auth := r.Header.Get("Authorization"); token == "" && strings.HasPrefix(auth, "Bearer ") {
			token = strings.TrimPrefix(auth, "Bearer ")
		}
		if !mediaauth.ValidPlaybackToken(token) {
			http.Error(w, "Playback lease required", http.StatusUnauthorized)
			return
		}
		q.Del("lease")
		r.URL.RawQuery = q.Encode()
		r.Header.Del("Authorization")
		r.Header.Del("Cookie")
		r.Header.Del(mediaauth.Header)
		r.Header.Del("X-LightNVR-Media-TLS")
		r.Header.Set(mediaauth.Header, token)
		r = mediaauth.PlaybackRequest(r)
		if method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 256*1024)
		}
		handler(w, r)
	})
}
