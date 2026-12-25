package audio

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"noduno/pkg/protocol"
)

func pactl(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "pactl", args...).Output()
}

func State(enabled bool) protocol.AudioState {
	state := protocol.AudioState{Enabled: enabled}
	sinks, err := playbackSinks()
	if err != nil {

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
				state.Message = "Detected ALSA devices via /proc/asound/pcm (install PulseAudio/PipeWire pactl for volume & live loopback control)."
				return state
			}
		}
		state.Message = "Audio requires pactl with JSON support and a running PulseAudio or PipeWire Pulse service."
		return state
	}
	current, _ := pactl("get-default-sink")
	for _, sink := range sinks {
		o := protocol.Output{ID: sink.Name, Name: sink.Description, Default: sink.Name == strings.TrimSpace(string(current)), Muted: sink.Mute, Mutable: true, Loopback: sink.MonitorSource != ""}
		if o.Name == "" {
			o.Name = o.ID
		}
		if len(sink.Volume) > 0 {
			peak := 0
			for _, ch := range sink.Volume {
				peak = max(peak, ch.Value)
			}
			level := min(100, (peak*100+32768)/65536)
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

func Set(s protocol.AudioSetting) bool {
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
	Volume            map[string]struct{ Value int }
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
