package remote

import (
	"sync/atomic"
	"time"

	"noduno/internal/admin/state"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type cameraControl struct {
	stream *client.Stream
	frame  protocol.CameraFrame
}

func cameraControlQueue(scope *state.ViewScope) (chan<- cameraControl, func(*client.Stream, uint64)) {
	controls := make(chan cameraControl, 16)
	ackCh := make(chan *client.Stream, 1)
	var pendingAckSeq atomic.Uint64
	go func() {
		for {
			select {
			case <-scope.Done:
				return
			case c := <-controls:
				if c.stream.WriteJSONTimeout(c.frame, 5*time.Second) != nil {
					c.stream.Close()
				}
				continue
			default:
			}
			select {
			case <-scope.Done:
				return
			case c := <-controls:
				if c.stream.WriteJSONTimeout(c.frame, 5*time.Second) != nil {
					c.stream.Close()
				}
			case st := <-ackCh:
				seq := pendingAckSeq.Load()
				if seq > 0 && st != nil {
					if st.WriteJSONTimeout(protocol.CameraFrame{Kind: "ack", Seq: seq}, 5*time.Second) != nil {
						st.Close()
					}
				}
			}
		}
	}()
	queueAck := func(st *client.Stream, seq uint64) {
		if seq == 0 || st == nil {
			return
		}
		pendingAckSeq.Store(seq)
		select {
		case ackCh <- st:
		default:
		}
	}
	return controls, queueAck
}
