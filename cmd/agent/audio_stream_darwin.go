//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AudioToolbox -framework CoreAudio -framework CoreFoundation
#include <AudioToolbox/AudioToolbox.h>
#include <CoreAudio/CoreAudio.h>
#include <CoreFoundation/CoreFoundation.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	AudioQueueRef queue;
	AudioQueueBufferRef bufs[3];
	pthread_mutex_t mu;
	unsigned char *ring;
	int ringCap;
	int ringLen;
	int stopped;
} NodunoAQCapture;

static void nodunoAQCallback(void *inUserData, AudioQueueRef inAQ, AudioQueueBufferRef inBuffer,
	const AudioTimeStamp *inStartTime, UInt32 inNumPackets, const AudioStreamPacketDescription *inPacketDesc) {
	NodunoAQCapture *cap = (NodunoAQCapture *)inUserData;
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

static NodunoAQCapture* nodunoStartAQ(const char *uid, int sampleRate, int bufBytes) {
	AudioStreamBasicDescription fmt = {0};
	fmt.mSampleRate = (Float64)sampleRate;
	fmt.mFormatID = kAudioFormatLinearPCM;
	fmt.mFormatFlags = kLinearPCMFormatFlagIsSignedInteger | kLinearPCMFormatFlagIsPacked;
	fmt.mBitsPerChannel = 16;
	fmt.mChannelsPerFrame = 1;
	fmt.mBytesPerFrame = 2;
	fmt.mFramesPerPacket = 1;
	fmt.mBytesPerPacket = 2;

	NodunoAQCapture *cap = (NodunoAQCapture *)calloc(1, sizeof(NodunoAQCapture));
	pthread_mutex_init(&cap->mu, NULL);
	cap->ringCap = bufBytes * 16;
	cap->ring = (unsigned char *)malloc(cap->ringCap);

	OSStatus st = AudioQueueNewInput(&fmt, nodunoAQCallback, cap, NULL, NULL, 0, &cap->queue);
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

static int nodunoDrainAQ(NodunoAQCapture *cap, unsigned char *out, int maxLen) {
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

static void nodunoStopAQ(NodunoAQCapture *cap) {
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
*/
import "C"

import (
	"fmt"
	"time"
	"unsafe"
)

func captureAudioPCM(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if err := checkMacMicAuth(); err != nil {
		return err
	}
	bufBytes := (sampleRate * 2 * latencyMs) / 1000
	if bufBytes < 640 {
		bufBytes = 640
	}
	var cuid *C.char
	if deviceID != "" {
		cuid = C.CString(deviceID)
		defer C.free(unsafe.Pointer(cuid))
	}
	cap := C.nodunoStartAQ(cuid, C.int(sampleRate), C.int(bufBytes))
	if cap == nil {
		return fmt.Errorf("microphone capture unavailable (check macOS microphone permission)")
	}
	defer C.nodunoStopAQ(cap)

	out := make([]byte, bufBytes*2)
	tick := time.NewTicker(time.Duration(latencyMs) * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
			n := int(C.nodunoDrainAQ(cap, (*C.uchar)(unsafe.Pointer(&out[0])), C.int(len(out))))
			if n > 0 {
				if !onPCM(out[:n]) {
					return nil
				}
			}
		}
	}
}
