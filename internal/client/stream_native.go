//go:build !js || !wasm

package client

import (
	"net/http"
	"strings"
	"time"

	"github.com/fasthttp/websocket"
	"noduno/internal/transport"
)

const sessionAPI = ""

func (c Client) StreamWithDirect(path string, enableDirect bool) (*Stream, error) {
	base, err := c.baseURL()
	if err != nil {
		return nil, err
	}
	dial := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		TLSClientConfig:  transport.TLSConfig(),
		NetDialContext:   dialWithPinnedFallback,
		ReadBufferSize:   64 << 10,
		WriteBufferSize:  64 << 10,
	}
	hdr := http.Header{
		"Authorization":       {"Bearer " + c.Token},
		transport.ProtoHeader: {transport.ProtoValue},
	}
	if enableDirect && !directDisabled() {
		hdr.Set(transport.DirectHeader, transport.DirectValue)
	}
	ws, res, err := dial.Dial("ws"+strings.TrimPrefix(base, "http")+path, hdr)
	if err != nil {
		transport.Global.RecordError()
		if res != nil {
			res.Body.Close()
			if res.StatusCode == 401 {
				return nil, Unauthorized
			}
		}
		return nil, err
	}
	directCap := false
	if res != nil {
		directCap = enableDirect && res.Header.Get(transport.DirectHeader) == transport.DirectValue
		res.Body.Close()
	}
	ws.SetReadLimit(transport.MaxPayloadSize + transport.HeaderSize + 64)
	transport.Global.SessionOpened()
	transport.Global.RecordRelaySession()
	return &Stream{Conn: ws, ndp2: true, directCapable: directCap, route: transport.RouteRelay}, nil
}
