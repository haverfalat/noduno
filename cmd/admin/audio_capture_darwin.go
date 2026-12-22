//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AudioToolbox -framework CoreAudio -framework CoreFoundation -framework Foundation
#include <AudioToolbox/AudioToolbox.h>
#include <CoreAudio/CoreAudio.h>
#include <CoreFoundation/CoreFoundation.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include "audio_output_darwin.h"

typedef struct {
	AudioQueueRef queue;
	AudioQueueBufferRef bufs[3];
	pthread_mutex_t mu;
	unsigned char *ring;
	int ringCap;
	int ringLen;
	int stopped;
} NodunoAdminAQCap;

static void nodunoAdminAQCallback(void *inUserData, AudioQueueRef inAQ, AudioQueueBufferRef inBuffer,
	const AudioTimeStamp *inStartTime, UInt32 inNumPackets, const AudioStreamPacketDescription *inPacketDesc) {
	NodunoAdminAQCap *cap = (NodunoAdminAQCap *)inUserData;
	if (!cap) return;
	pthread_mutex_lock(&cap->mu);
	if (!cap->stopped && inBuffer->mAudioDataByteSize > 0) {
		int add = (int)inBuffer->mAudioDataByteSize;
		if (cap->ringLen + add <= cap->ringCap) {
			memcpy(cap->ring + cap->ringLen, inBuffer->mAudioData, add);
			cap->ringLen += add;
		}
	}
	int stopped = cap->stopped;
	pthread_mutex_unlock(&cap->mu);
	if (!stopped) {
		AudioQueueEnqueueBuffer(inAQ, inBuffer, 0, NULL);
	}
}

static NodunoAdminAQCap* nodunoAdminStartAQ(const char *uid, int sampleRate, int bufBytes) {
	AudioStreamBasicDescription fmt = {0};
	fmt.mSampleRate = (Float64)sampleRate;
	fmt.mFormatID = kAudioFormatLinearPCM;
	fmt.mFormatFlags = kLinearPCMFormatFlagIsSignedInteger | kLinearPCMFormatFlagIsPacked;
	fmt.mBitsPerChannel = 16;
	fmt.mChannelsPerFrame = 1;
	fmt.mBytesPerFrame = 2;
	fmt.mFramesPerPacket = 1;
	fmt.mBytesPerPacket = 2;

	NodunoAdminAQCap *cap = (NodunoAdminAQCap *)calloc(1, sizeof(NodunoAdminAQCap));
	if (!cap) return NULL;
	pthread_mutex_init(&cap->mu, NULL);
	cap->ringCap = bufBytes * 16;
	cap->ring = (unsigned char *)malloc(cap->ringCap);

	OSStatus st = AudioQueueNewInput(&fmt, nodunoAdminAQCallback, cap, NULL, NULL, 0, &cap->queue);
	if (st != noErr || !cap->queue) {
		free(cap->ring);
		pthread_mutex_destroy(&cap->mu);
		free(cap);
		return NULL;
	}
	if (uid && uid[0] != '\0') {
		CFStringRef cfUID = CFStringCreateWithCString(NULL, uid, kCFStringEncodingUTF8);
		if (cfUID) {
			AudioQueueSetProperty(cap->queue, kAudioQueueProperty_CurrentDevice, &cfUID, sizeof(cfUID));
			CFRelease(cfUID);
		}
	}
	for (int i = 0; i < 3; i++) {
		AudioQueueAllocateBuffer(cap->queue, (UInt32)bufBytes, &cap->bufs[i]);
		AudioQueueEnqueueBuffer(cap->queue, cap->bufs[i], 0, NULL);
	}
	if (AudioQueueStart(cap->queue, NULL) != noErr) {
		AudioQueueDispose(cap->queue, true);
		free(cap->ring);
		pthread_mutex_destroy(&cap->mu);
		free(cap);
		return NULL;
	}
	return cap;
}

static int nodunoAdminDrainAQ(NodunoAdminAQCap *cap, unsigned char *out, int maxLen) {
	if (!cap) return 0;
	pthread_mutex_lock(&cap->mu);
	int n = cap->ringLen;
	if (n > maxLen) n = maxLen;
	if (n > 0) {
		memcpy(out, cap->ring, n);
		if (cap->ringLen > n) {
			memmove(cap->ring, cap->ring + n, cap->ringLen - n);
		}
		cap->ringLen -= n;
	}
	pthread_mutex_unlock(&cap->mu);
	return n;
}

static void nodunoAdminStopAQ(NodunoAdminAQCap *cap) {
	if (!cap) return;
	pthread_mutex_lock(&cap->mu);
	cap->stopped = 1;
	pthread_mutex_unlock(&cap->mu);
	AudioQueueStop(cap->queue, true);
	AudioQueueDispose(cap->queue, true);
	free(cap->ring);
	pthread_mutex_destroy(&cap->mu);
	free(cap);
}

static AudioDeviceID* nodunoAdminListDevs(UInt32 *count, AudioDeviceID *defIn, AudioDeviceID *defOut) {
	AudioObjectPropertyAddress devs = {kAudioHardwarePropertyDevices, kAudioObjectPropertyScopeGlobal, 0};
	UInt32 bytes = 0;
	if (AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &devs, 0, NULL, &bytes) != 0 || bytes == 0) return NULL;
	AudioDeviceID *ids = (AudioDeviceID *)malloc(bytes);
	if (!ids) return NULL;
	if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &devs, 0, NULL, &bytes, ids) != 0) {
		free(ids);
		return NULL;
	}
	*count = bytes / sizeof(AudioDeviceID);
	AudioObjectPropertyAddress defKey = {kAudioHardwarePropertyDefaultInputDevice, kAudioObjectPropertyScopeGlobal, 0};
	UInt32 sz = sizeof(*defIn);
	AudioObjectGetPropertyData(kAudioObjectSystemObject, &defKey, 0, NULL, &sz, defIn);
	AudioObjectPropertyAddress defOutKey = {kAudioHardwarePropertyDefaultOutputDevice, kAudioObjectPropertyScopeGlobal, 0};
	sz = sizeof(*defOut);
	AudioObjectGetPropertyData(kAudioObjectSystemObject, &defOutKey, 0, NULL, &sz, defOut);
	return ids;
}

static int nodunoAdminReadScope(AudioDeviceID id, AudioObjectPropertyScope scope, char *name, char *uid) {
	AudioObjectPropertyAddress key = {kAudioDevicePropertyStreams, scope, 0};
	UInt32 size = 0;
	if (AudioObjectGetPropertyDataSize(id, &key, 0, NULL, &size) != 0 || size == 0) return 0;
	key.mScope = kAudioObjectPropertyScopeGlobal;
	for (int i = 0; i < 2; i++) {
		key.mSelector = i ? kAudioDevicePropertyDeviceUID : kAudioObjectPropertyName;
		CFStringRef str = NULL;
		size = sizeof(str);
		if (AudioObjectGetPropertyData(id, &key, 0, NULL, &size, &str) != 0 || !str) return 0;
		Boolean ok = CFStringGetCString(str, i ? uid : name, 512, kCFStringEncodingUTF8);
		CFRelease(str);
		if (!ok) return 0;
	}
	return 1;
}
*/
import "C"

import (
	"fmt"
	"strings"
	"time"
	"unsafe"
)

type localMicDevice struct {
	ID      string
	Name    string
	Kind    string // "input" or "output"
	Default bool
}

func listLocalMics() []localMicDevice {
	var count C.UInt32
	var defIn, defOut C.AudioDeviceID
	ids := C.nodunoAdminListDevs(&count, &defIn, &defOut)
	if ids == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(ids))
	var out []localMicDevice
	for _, id := range unsafe.Slice(ids, int(count)) {
		var name, uid [512]C.char
		if C.nodunoAdminReadScope(id, C.kAudioObjectPropertyScopeInput, &name[0], &uid[0]) != 0 {
			out = append(out, localMicDevice{
				ID:      C.GoString(&uid[0]),
				Name:    C.GoString(&name[0]),
				Kind:    "input",
				Default: id == defIn,
			})
		}
	}
	if C.nodunoPlaybackAvailable() != 0 {
		for _, id := range unsafe.Slice(ids, int(count)) {
			var name, uid [512]C.char
			if C.nodunoAdminReadScope(id, C.kAudioObjectPropertyScopeOutput, &name[0], &uid[0]) != 0 {
				out = append(out, localMicDevice{
					ID:      "out:" + C.GoString(&uid[0]),
					Name:    C.GoString(&name[0]),
					Kind:    "output",
					Default: id == defOut,
				})
			}
		}
	}
	return out
}

func captureLocalOutputMac(outID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if C.nodunoPlaybackAvailable() == 0 {
		return fmt.Errorf("local output capture requires macOS 14.2 or later")
	}
	var uid *C.char
	if outID != "" && outID != "default" {
		uid = C.CString(outID)
		defer C.free(unsafe.Pointer(uid))
	}
	var code C.int32_t
	tap := C.nodunoStartPlayback(uid, C.uint(sampleRate), &code)
	if tap == nil {
		return fmt.Errorf("Core Audio output capture failed (%d). Check system audio recording permission", int32(code))
	}
	defer C.nodunoStopPlayback(tap)
	tick := time.NewTicker(time.Duration(latencyMs) * time.Millisecond)
	defer tick.Stop()
	pcm := make([]int16, max(320, sampleRate*latencyMs/500))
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

func captureLocalMic(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if strings.HasPrefix(deviceID, "out:") {
		return captureLocalOutputMac(strings.TrimPrefix(deviceID, "out:"), sampleRate, latencyMs, stop, onPCM)
	}
	if err := requestLocalMicPermission(); err != nil {
		return err
	}
	bufBytes := (sampleRate * 2 * latencyMs) / 1000
	if bufBytes < 640 {
		bufBytes = 640
	}
	var cuid *C.char
	if deviceID != "" && deviceID != "default" {
		cuid = C.CString(deviceID)
		defer C.free(unsafe.Pointer(cuid))
	}
	cap := C.nodunoAdminStartAQ(cuid, C.int(sampleRate), C.int(bufBytes))
	if cap == nil {
		return fmt.Errorf("local microphone capture unavailable (check macOS microphone permission)")
	}
	defer C.nodunoAdminStopAQ(cap)

	out := make([]byte, bufBytes*2)
	tick := time.NewTicker(time.Duration(latencyMs) * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
			n := int(C.nodunoAdminDrainAQ(cap, (*C.uchar)(unsafe.Pointer(&out[0])), C.int(len(out))))
			if n > 0 {
				if !onPCM(out[:n]) {
					return nil
				}
			}
		}
	}
}
