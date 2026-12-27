//go:build linux

package audio

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"noduno/internal/agent/ipc"
	"noduno/pkg/protocol"
)

func pactl(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return ipc.LinuxUserCommand(ctx, "pactl", args...).Output()
}

func wpctl(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return ipc.LinuxUserCommand(ctx, "wpctl", args...).Output()
}

func State(enabled bool) protocol.AudioState {
	state := protocol.AudioState{Enabled: enabled}
	sinks, err := playbackSinks()
	if err != nil {
		if wpState, ok := wpctlState(enabled); ok {
			return wpState
		}
		if raw, perr := os.ReadFile("/proc/asound/pcm"); perr == nil && len(raw) > 0 {
			for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				parts := strings.Split(line, ":")
				if len(parts) < 3 {
					continue
				}
				id := strings.TrimSpace(parts[0])
				name := strings.TrimSpace(parts[1])
				if name == "" {
					name = id
				}
				if strings.Contains(line, "playback") {
					state.Outputs = append(state.Outputs, protocol.Output{ID: "alsa:" + id, Name: name})
				}
				if strings.Contains(line, "capture") {
					state.Inputs = append(state.Inputs, protocol.InputDevice{ID: "alsa:" + id, Name: name, Available: true, SampleRate: 44100, Channels: 2})
				}
			}
			if len(state.Outputs) > 0 || len(state.Inputs) > 0 {
				state.Message = "Detected ALSA devices via /proc/asound/pcm (install pipewire-pulse / pactl for volume & live loopback control)."
				return state
			}
		}
		state.Message = "Audio requires PulseAudio or PipeWire (pactl / wpctl) in an active user session."
		return state
	}
	current, _ := pactl("get-default-sink")
	curSink := strings.TrimSpace(string(current))
	for _, sink := range sinks {
		o := protocol.Output{
			ID:       sink.Name,
			Name:     sink.Description,
			Default:  sink.Name == curSink,
			Muted:    sink.Mute,
			Mutable:  true,
			Loopback: sink.MonitorSource != "",
		}
		if o.Name == "" {
			o.Name = o.ID
		}
		if len(sink.Volume) > 0 {
			peak := 0
			for _, ch := range sink.Volume {
				if ch.Value > peak {
					peak = ch.Value
				} else if ch.ValuePercent != "" {
					pctStr := strings.TrimSuffix(strings.TrimSpace(ch.ValuePercent), "%")
					if pct, perr := strconv.Atoi(pctStr); perr == nil {
						v := (pct * 65536) / 100
						if v > peak {
							peak = v
						}
					}
				}
			}
			level := min(100, max(0, (peak*100+32768)/65536))
			o.Volume = &level
			o.Adjustable = true
		}
		state.Outputs = append(state.Outputs, o)
	}
	if srcData, err := pactl("--format=json", "list", "sources"); err == nil {
		var sources []struct {
			Name, Description string
			MonitorOfSink     string `json:"monitor_of_sink"`
			SampleSpec        struct {
				Rate     int
				Channels int
			} `json:"sample_spec"`
		}
		if json.Unmarshal(srcData, &sources) == nil {
			curSrc, _ := pactl("get-default-source")
			defSrc := strings.TrimSpace(string(curSrc))
			for _, src := range sources {
				name := src.Description
				if name == "" {
					name = src.Name
				}
				if src.MonitorOfSink != "" {
					name = "[Output Loopback] " + name
				}
				rate := src.SampleSpec.Rate
				if rate == 0 {
					rate = 44100
				}
				ch := src.SampleSpec.Channels
				if ch == 0 {
					ch = 1
				}
				state.Inputs = append(state.Inputs, protocol.InputDevice{
					ID:         src.Name,
					Name:       name,
					Default:    src.Name == defSrc,
					Available:  true,
					SampleRate: rate,
					Channels:   ch,
				})
			}
		}
	}
	return state
}

func wpctlState(enabled bool) (protocol.AudioState, bool) {
	out, err := wpctl("get-volume", "@DEFAULT_AUDIO_SINK@")
	if err != nil {
		return protocol.AudioState{}, false
	}
	s := strings.TrimSpace(string(out))
	// Format: "Volume: 0.65" or "Volume: 0.65 [MUTED]"
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return protocol.AudioState{}, false
	}
	volFloat, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return protocol.AudioState{}, false
	}
	level := min(100, max(0, int(math.Round(volFloat*100))))
	muted := strings.Contains(s, "MUTED")
	state := protocol.AudioState{
		Enabled: enabled,
		Outputs: []protocol.Output{
			{
				ID:         "wpctl:@DEFAULT_AUDIO_SINK@",
				Name:       "Default PipeWire Output",
				Default:    true,
				Volume:     &level,
				Muted:      muted,
				Adjustable: true,
				Mutable:    true,
			},
		},
	}
	return state, true
}

func Set(s protocol.AudioSetting) bool {
	if strings.HasPrefix(s.Output, "wpctl:") {
		target := strings.TrimPrefix(s.Output, "wpctl:")
		if s.Muted != nil {
			val := "0"
			if *s.Muted {
				val = "1"
			}
			if _, err := wpctl("set-mute", target, val); err != nil {
				return false
			}
		}
		if s.Volume != nil {
			pct := min(100, max(0, *s.Volume))
			if _, err := wpctl("set-volume", target, strconv.Itoa(pct)+"%"); err != nil {
				return false
			}
		}
		return true
	}
	if s.Input != "" && s.Default {
		if strings.HasPrefix(s.Input, "-") || !s.ValidFor(State(true)) {
			return false
		}
		_, err := pactl("set-default-source", s.Input)
		return err == nil
	}
	if strings.HasPrefix(s.Output, "-") || !s.ValidFor(State(true)) {
		return false
	}
	if s.Default {
		_, err := pactl("set-default-sink", s.Output)
		return err == nil
	}
	if s.Muted != nil {
		val := "0"
		if *s.Muted {
			val = "1"
		}
		if _, err := pactl("set-sink-mute", s.Output, val); err != nil {
			return false
		}
	}
	if s.Volume != nil {
		if _, err := pactl("set-sink-volume", s.Output, strconv.Itoa(*s.Volume)+"%"); err != nil {
			return false
		}
	}
	return true
}

type playbackSink struct {
	Name, Description string
	MonitorSource     string `json:"monitor_source"`
	Mute              bool   `json:"mute"`
	Volume            map[string]struct {
		Value        int    `json:"value"`
		ValuePercent string `json:"value_percent"`
	} `json:"volume"`
}

func playbackSinks() ([]playbackSink, error) {
	data, err := pactl("--format=json", "list", "sinks")
	if err != nil {
		return nil, err
	}
	var sinks []playbackSink
	err = json.Unmarshal(data, &sinks)
	return sinks, err
}
