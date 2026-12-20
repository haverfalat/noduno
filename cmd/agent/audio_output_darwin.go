//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework CoreAudio -framework Foundation
#include <stdlib.h>
#include "audio_output_darwin.h"
*/
import "C"

import (
	"fmt"
	"time"
	"unsafe"
)

func macPlaybackAvailable() bool { return C.nodunoPlaybackAvailable() != 0 }

func captureOutputPCM(deviceID string, sampleRate, latencyMS int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if !macPlaybackAvailable() {
		return fmt.Errorf("playback capture requires macOS 14.2 or later")
	}
	var uid *C.char
	if deviceID != "" && deviceID != "all" {
		_, devices := outputs()
		if _, ok := devices[deviceID]; !ok {
			return fmt.Errorf("playback output is unavailable")
		}
		uid = C.CString(deviceID)
		defer C.free(unsafe.Pointer(uid))
	}
	var code C.int32_t
	tap := C.nodunoStartPlayback(uid, C.uint(sampleRate), &code)
	if tap == nil {
		return fmt.Errorf("Core Audio playback capture failed (%d). Check system audio recording permission", int32(code))
	}
	defer C.nodunoStopPlayback(tap)
	tick := time.NewTicker(time.Duration(latencyMS) * time.Millisecond)
	defer tick.Stop()
	pcm := make([]int16, max(320, sampleRate*latencyMS/500))
	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
			n := int(C.nodunoReadPlayback(tap, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.uint(len(pcm))))
			if n > 0 && !onPCM(unsafe.Slice((*byte)(unsafe.Pointer(&pcm[0])), n*2)) {
				return nil
			}
		}
	}
}
