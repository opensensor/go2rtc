package rtsp

import (
	"net"
	"net/http"
	"strings"

	"github.com/AlexxIT/go2rtc/internal/app"
	"github.com/AlexxIT/go2rtc/internal/mediaauth"
	"github.com/AlexxIT/go2rtc/internal/streams"
	"github.com/AlexxIT/go2rtc/pkg/rtsp"
	"github.com/AlexxIT/go2rtc/pkg/tcp"
)

var playbackAddress string
var playbackPacketSize uint16

func StartPlayback() {
	if playbackAddress != "" {
		go listenPlayback(playbackAddress, playbackPacketSize)
	}
}

func listenPlayback(address string, packetSize uint16) {
	ln, err := mediaauth.ListenPlayback(address)
	if err != nil {
		log.Error().Err(err).Msg("[rtsp] playback listen")
		return
	}
	defer ln.Close()
	log.Info().Str("addr", address).Msg("[rtsp] playback listen")
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go servePlayback(conn, packetSize)
	}
}

func servePlayback(socket net.Conn, packetSize uint16) {
	conn := rtsp.NewServer(socket)
	defer conn.Close()
	conn.PacketSize = packetSize
	conn.SessionName = app.UserAgent

	var lease *mediaauth.Lease
	var stream *streams.Stream
	added := false
	stop := func() {}
	defer func() {
		stop()
		if added {
			stream.RemoveConsumer(conn)
		}
	}()

	conn.Listen(func(msg any) {
		if msg != rtsp.MethodDescribe || stream == nil {
			return
		}
		for _, media := range defaultMedias {
			conn.Medias = append(conn.Medias, media.Clone())
		}
		conn.Medias = lease.Filter(conn.Medias)
		added = stream.AddConsumer(conn) == nil
		if added {
			stop = lease.Watch(func() { _ = socket.Close() })
		}
	})

	if err := conn.AcceptPlayback(func(req *tcp.Request) bool {
		headers := http.Request{Header: http.Header(req.Header)}
		user, token, ok := headers.BasicAuth()
		source := strings.TrimPrefix(req.URL.Path, "/")
		if !ok || user != "lightnvr" || req.URL.RawQuery != "" || source == "" || strings.Contains(source, "/") {
			return false
		}
		var err error
		lease, err = mediaauth.AcquirePlayback(token, source)
		if err != nil {
			return false
		}
		stream = streams.Get(source)
		return true
	}); err == nil && added {
		_ = conn.Handle()
	}
}
