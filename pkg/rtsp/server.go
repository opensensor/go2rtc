package rtsp

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/tcp"
)

var FailedAuth = errors.New("failed authentication")

func NewServer(conn net.Conn) *Conn {
	return &Conn{
		Connection: core.Connection{
			ID:         core.NewID(),
			FormatName: "rtsp",
			Protocol:   "rtsp+tcp",
			RemoteAddr: conn.RemoteAddr().String(),
		},
		conn:   conn,
		reader: bufio.NewReader(conn),
	}
}

func (c *Conn) Auth(username, password string) {
	info := url.UserPassword(username, password)
	c.auth = tcp.NewAuth(info)
}

func (c *Conn) Accept() error {
	return c.accept(nil)
}

// AcceptPlayback restricts negotiations to one authenticated egress stream.
func (c *Conn) AcceptPlayback(authorize func(*tcp.Request) bool) error {
	return c.accept(authorize)
}

func (c *Conn) accept(authorize func(*tcp.Request) bool) error {
	described := false
	for {
		req, err := c.ReadRequest()
		if err != nil {
			return err
		}

		if authorize != nil {
			status := ""
			switch req.Method {
			case MethodOptions, MethodTeardown:
			case MethodDescribe:
				if described {
					status = "455 Method Not Valid in This State"
				} else if !authorize(req) {
					status = "401 Unauthorized"
				} else {
					described = true
					c.URL = req.URL
					c.UserAgent = req.Header.Get("User-Agent")
				}
			case MethodSetup:
				if !described {
					status = "455 Method Not Valid in This State"
				}
			case MethodPlay:
				if !described || c.session == "" {
					status = "455 Method Not Valid in This State"
				}
			default:
				status = "405 Method Not Allowed"
			}
			if status != "" {
				res := &tcp.Response{Status: status, Request: req}
				if status == "401 Unauthorized" {
					res.Header = map[string][]string{"Www-Authenticate": {`Basic realm="LightNVR playback"`}}
				}
				if err = c.WriteResponse(res); err != nil {
					return err
				}
				if status == "401 Unauthorized" && req.Header.Get("Authorization") == "" {
					continue
				}
				return FailedAuth
			}
		}

		if c.URL == nil {
			c.URL = req.URL
			c.UserAgent = req.Header.Get("User-Agent")
		}

		c.Fire(req)

		if valid, empty := c.auth.Validate(req); !valid {
			res := &tcp.Response{
				Status:  "401 Unauthorized",
				Header:  map[string][]string{"Www-Authenticate": {`Basic realm="go2rtc"`}},
				Request: req,
			}
			if err = c.WriteResponse(res); err != nil {
				return err
			}
			if empty {
				// eliminate false positive: ffmpeg sends first request without
				// authorization header even if the user provides credentials
				continue
			}
			return FailedAuth
		}

		// Receiver: OPTIONS > DESCRIBE > SETUP... > PLAY > TEARDOWN
		// Sender: OPTIONS > ANNOUNCE > SETUP... > RECORD > TEARDOWN
		switch req.Method {
		case MethodOptions:
			methods := "OPTIONS, SETUP, TEARDOWN, DESCRIBE, PLAY, PAUSE, ANNOUNCE, RECORD"
			if authorize != nil {
				methods = "OPTIONS, DESCRIBE, SETUP, PLAY, TEARDOWN"
			}
			res := &tcp.Response{
				Header:  map[string][]string{"Public": {methods}},
				Request: req,
			}
			if err = c.WriteResponse(res); err != nil {
				return err
			}

		case MethodAnnounce:
			if req.Header.Get("Content-Type") != "application/sdp" {
				return errors.New("wrong content type")
			}

			c.SDP = string(req.Body) // for info

			c.Medias, err = UnmarshalSDP(req.Body)
			if err != nil {
				return err
			}

			for _, media := range c.Medias {
				if len(media.Codecs) == 0 {
					return errors.New("SDP media has no codecs")
				}
			}

			// TODO: fix someday...
			for i, media := range c.Medias {
				track := core.NewReceiver(media, media.Codecs[0])
				track.ID = byte(i * 2)
				c.Receivers = append(c.Receivers, track)
			}

			c.mode = core.ModePassiveProducer
			c.Fire(MethodAnnounce)

			res := &tcp.Response{Request: req}
			if err = c.WriteResponse(res); err != nil {
				return err
			}

		case MethodDescribe:
			c.mode = core.ModePassiveConsumer
			c.Fire(MethodDescribe)

			if c.Senders == nil {
				res := &tcp.Response{
					Status:  "404 Not Found",
					Request: req,
				}
				return c.WriteResponse(res)
			}

			res := &tcp.Response{
				Header: map[string][]string{
					"Content-Type": {"application/sdp"},
				},
				Request: req,
			}

			// convert tracks to real output medias medias
			var medias []*core.Media
			for i, track := range c.Senders {
				media := &core.Media{
					Kind:      core.GetKind(track.Codec.Name),
					Direction: core.DirectionRecvonly,
					Codecs:    []*core.Codec{track.Codec},
					ID:        "trackID=" + strconv.Itoa(i),
				}
				medias = append(medias, media)
			}

			for i, track := range c.Receivers {
				media := &core.Media{
					Kind:      core.GetKind(track.Codec.Name),
					Direction: core.DirectionSendonly,
					Codecs:    []*core.Codec{track.Codec},
					ID:        "trackID=" + strconv.Itoa(i+len(c.Senders)),
				}
				medias = append(medias, media)
			}

			res.Body, err = core.MarshalSDP(c.SessionName, medias)
			if err != nil {
				return err
			}

			c.SDP = string(res.Body) // for info

			if err = c.WriteResponse(res); err != nil {
				return err
			}

		case MethodSetup:
			res := &tcp.Response{
				Header:  map[string][]string{},
				Request: req,
			}

			// Test if client requests TCP transport, otherwise return 461 Transport not supported
			// This allows smart clients who initially requested UDP to fall back on TCP transport
			if tr := req.Header.Get("Transport"); strings.HasPrefix(tr, "RTP/AVP/TCP") {
				if c.session == "" {
					c.session = core.RandString(8, 10)
				}

				c.state.Store(StateSetup)

				if c.mode == core.ModePassiveConsumer {
					if i := reqTrackID(req); i >= 0 && i < len(c.Senders)+len(c.Receivers) {
						if i < len(c.Senders) {
							c.Senders[i].Media.ID = MethodSetup
						} else {
							c.Receivers[i-len(c.Senders)].Media.ID = MethodSetup
						}
						tr = fmt.Sprintf("RTP/AVP/TCP;unicast;interleaved=%d-%d", i*2, i*2+1)
						res.Header.Set("Transport", tr)
					} else {
						res.Status = "400 Bad Request"
					}
				} else {
					res.Header.Set("Transport", tr)
				}
			} else {
				res.Status = "461 Unsupported transport"
			}

			if err = c.WriteResponse(res); err != nil {
				return err
			}

		case MethodRecord, MethodPlay:
			if c.mode == core.ModePassiveConsumer {
				// stop unconfigured senders
				for _, track := range c.Senders {
					if track.Media.ID != MethodSetup {
						track.Close()
					}
				}
			}

			res := &tcp.Response{Request: req}
			err = c.WriteResponse(res)
			c.playOK.Store(true)
			return err

		case MethodTeardown:
			res := &tcp.Response{Request: req}
			_ = c.WriteResponse(res)
			c.state.Store(StateNone)
			return c.conn.Close()

		default:
			return fmt.Errorf("unsupported method: %s", req.Method)
		}
	}
}

func reqTrackID(req *tcp.Request) int {
	var s string
	if req.URL.RawQuery != "" {
		s = req.URL.RawQuery
	} else {
		s = req.URL.Path
	}
	if i := strings.LastIndexByte(s, '='); i > 0 {
		if i, err := strconv.Atoi(s[i+1:]); err == nil {
			return i
		}
	}
	return -1
}
