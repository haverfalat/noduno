package main

import (
	"encoding/binary"
	"math"
	"sync"
	"time"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func nativeAudioStream(conn *client.Stream) {
	defer client.InteractiveStream()()
	var writeMu sync.Mutex
	send := func(f protocol.AudioStreamFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(f)
	}
	sendBinary := func(af client.AudioFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteAudioFrame(af)
	}

	st := audioState(true)
	if err := send(protocol.AudioStreamFrame{Kind: "list", Inputs: st.Inputs, Outputs: st.Outputs}); err != nil {
		return
	}

	var mu sync.Mutex
	var stopCap func()
	var talkPlayer *agentAudioPlayer
	stopActive := func() {
		mu.Lock()
		fn := stopCap
		stopCap = nil
		mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	stopTalk := func() {
		mu.Lock()
		tp := talkPlayer
		talkPlayer = nil
		mu.Unlock()
		if tp != nil {
			tp.Close()
		}
	}
	defer func() {
		stopActive()
		stopTalk()
	}()

	for {
		var frame protocol.AudioStreamFrame
		if err := conn.ReadJSON(&frame); err != nil {
			return
		}
		switch frame.Kind {
		case "list":
			st := audioState(true)
			_ = send(protocol.AudioStreamFrame{Kind: "list", Inputs: st.Inputs, Outputs: st.Outputs})
		case "stop":
			stopActive()
		case "talk_start":
			stopTalk()
			rate := frame.SampleRate
			if rate == 0 {
				rate = 24000
			}
			rate = max(8000, min(rate, 48000))
			tp, err := newAgentAudioPlayer(frame.Device, rate)
			if err != nil {
				_ = send(protocol.AudioStreamFrame{Kind: "error", Device: frame.Device, Error: err.Error()})
				continue
			}
			mu.Lock()
			talkPlayer = tp
			mu.Unlock()
		case "talk_data":
			if len(frame.Data) == 0 {
				continue
			}
			mu.Lock()
			tp := talkPlayer
			mu.Unlock()
			if tp != nil {
				tp.Write(frame.Data)
			}
		case "talk_stop":
			stopTalk()
		case "start":
			stopActive()
			rate := frame.SampleRate
			if rate == 0 {
				rate = 24000
			}
			rate = max(8000, min(rate, 48000))
			latency := frame.LatencyMs
			if latency == 0 {
				latency = 80
			}
			latency = max(20, min(latency, 500))
			capture := captureAudioPCM
			switch frame.Source {
			case "", protocol.AudioSourceMicrophone:
			case protocol.AudioSourceOutput:
				capture = captureOutputPCM
			default:
				_ = send(protocol.AudioStreamFrame{Kind: "error", Error: "Unknown audio source"})
				continue
			}
			dev := frame.Device
			useBinary := frame.Binary
			done := make(chan struct{})
			mu.Lock()
			stopCap = func() { close(done) }
			mu.Unlock()

			go func(deviceID string, sampleRate, latencyMs int, binaryMode bool, stop <-chan struct{}) {
				var seq uint32
				err := capture(deviceID, sampleRate, latencyMs, stop, func(pcm []byte) bool {
					lvl := pcmRMS(pcm)
					if binaryMode {
						seq++
						if err := sendBinary(client.AudioFrame{
							SampleRate: sampleRate,
							Channels:   1,
							Seq:        seq,
							Timestamp:  time.Now().UnixMicro(),
							Level:      float32(lvl),
							Data:       pcm,
						}); err != nil {
							return false
						}
						return true
					}
					if err := send(protocol.AudioStreamFrame{
						Kind:       "audio",
						Device:     deviceID,
						SampleRate: sampleRate,
						Channels:   1,
						Level:      lvl,
						Data:       append([]byte(nil), pcm...),
					}); err != nil {
						return false
					}
					return true
				})
				if err != nil {
					_ = send(protocol.AudioStreamFrame{Kind: "error", Device: deviceID, Error: err.Error()})
					st := audioState(true)
					_ = send(protocol.AudioStreamFrame{Kind: "list", Inputs: st.Inputs, Outputs: st.Outputs})
				}
			}(dev, rate, latency, useBinary, done)
		}
	}
}

func pcmRMS(pcm []byte) float64 {
	n := len(pcm) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := 0; i+1 < len(pcm); i += 2 {
		s := float64(int16(binary.LittleEndian.Uint16(pcm[i:i+2]))) / 32768.0
		sum += s * s
	}
	rms := math.Sqrt(sum / float64(n))
	if rms > 1 {
		return 1
	}
	return rms
}
