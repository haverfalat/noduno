//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AudioToolbox -framework CoreFoundation
#include <AudioToolbox/AudioToolbox.h>
#include <CoreFoundation/CoreFoundation.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	AudioQueueRef queue;
	pthread_mutex_t mu;
	int stopped;
	int started;
	int queued;
} NodunoAgentAQPlay;

static void nodunoAgentAQPlayCallback(void *inUserData, AudioQueueRef inAQ, AudioQueueBufferRef inBuffer) {
	AudioQueueFreeBuffer(inAQ, inBuffer);
}

static NodunoAgentAQPlay* nodunoAgentOpenPlay(const char *uid, int sampleRate) {
	AudioStreamBasicDescription fmt = {0};
	fmt.mSampleRate = (Float64)sampleRate;
	fmt.mFormatID = kAudioFormatLinearPCM;
	fmt.mFormatFlags = kLinearPCMFormatFlagIsSignedInteger | kLinearPCMFormatFlagIsPacked;
	fmt.mBitsPerChannel = 16;
	fmt.mChannelsPerFrame = 1;
	fmt.mBytesPerFrame = 2;
	fmt.mFramesPerPacket = 1;
	fmt.mBytesPerPacket = 2;

	NodunoAgentAQPlay *p = (NodunoAgentAQPlay *)calloc(1, sizeof(NodunoAgentAQPlay));
	if (!p) return NULL;
	pthread_mutex_init(&p->mu, NULL);
	if (AudioQueueNewOutput(&fmt, nodunoAgentAQPlayCallback, p, NULL, NULL, 0, &p->queue) != noErr || !p->queue) {
		pthread_mutex_destroy(&p->mu);
		free(p);
		return NULL;
	}
	if (uid && uid[0] != '\0') {
		CFStringRef cfUID = CFStringCreateWithCString(NULL, uid, kCFStringEncodingUTF8);
		if (cfUID) {
			AudioQueueSetProperty(p->queue, kAudioQueueProperty_CurrentDevice, &cfUID, sizeof(cfUID));
			CFRelease(cfUID);
		}
	}
	return p;
}

static void nodunoAgentWritePlay(NodunoAgentAQPlay *p, const unsigned char *data, int len) {
	if (!p || len <= 0) return;
	pthread_mutex_lock(&p->mu);
	if (!p->stopped) {
		AudioQueueBufferRef buf = NULL;
		if (AudioQueueAllocateBuffer(p->queue, (UInt32)len, &buf) == noErr && buf) {
			memcpy(buf->mAudioData, data, len);
			buf->mAudioDataByteSize = (UInt32)len;
			if (AudioQueueEnqueueBuffer(p->queue, buf, 0, NULL) == noErr) {
				p->queued++;
				if (!p->started && p->queued >= 2) {
					if (AudioQueueStart(p->queue, NULL) == noErr) {
						p->started = 1;
					}
				}
			} else {
				AudioQueueFreeBuffer(p->queue, buf);
			}
		}
	}
	pthread_mutex_unlock(&p->mu);
}

static void nodunoAgentClosePlay(NodunoAgentAQPlay *p) {
	if (!p) return;
	pthread_mutex_lock(&p->mu);
	p->stopped = 1;
	pthread_mutex_unlock(&p->mu);
	AudioQueueStop(p->queue, true);
	AudioQueueDispose(p->queue, true);
	pthread_mutex_destroy(&p->mu);
	free(p);
}
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

type agentAudioPlayer struct {
	mu      sync.Mutex
	handles []*C.NodunoAgentAQPlay
}

func newAgentAudioPlayer(deviceID string, sampleRate int) (*agentAudioPlayer, error) {
	openOne := func(uid string) *C.NodunoAgentAQPlay {
		var cuid *C.char
		if uid != "" {
			cuid = C.CString(uid)
			defer C.free(unsafe.Pointer(cuid))
		}
		return C.nodunoAgentOpenPlay(cuid, C.int(sampleRate))
	}

	var handles []*C.NodunoAgentAQPlay
	if deviceID == "all" {
		outs, _ := outputs()
		for _, o := range outs {
			if h := openOne(o.ID); h != nil {
				handles = append(handles, h)
			}
		}
	}
	if len(handles) == 0 {
		uid := deviceID
		if uid == "all" || uid == "default" {
			uid = ""
		}
		h := openOne(uid)
		if h == nil {
			return nil, fmt.Errorf("macOS audio output unavailable")
		}
		handles = append(handles, h)
	}
	return &agentAudioPlayer{handles: handles}, nil
}

func (p *agentAudioPlayer) Write(pcm []byte) {
	if p == nil || len(pcm) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, h := range p.handles {
		if h != nil {
			C.nodunoAgentWritePlay(h, (*C.uchar)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)))
		}
	}
}

func (p *agentAudioPlayer) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, h := range p.handles {
		if h != nil {
			C.nodunoAgentClosePlay(h)
		}
	}
	p.handles = nil
}
