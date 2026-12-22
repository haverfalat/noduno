//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AudioToolbox -framework CoreFoundation
#include <AudioToolbox/AudioToolbox.h>
#include <CoreFoundation/CoreFoundation.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

#define NODUNO_AGENT_PLAY_BUFS 4

typedef struct {
	AudioQueueRef queue;
	AudioQueueBufferRef bufs[NODUNO_AGENT_PLAY_BUFS];
	pthread_mutex_t mu;
	unsigned char *ring;
	int ringCap;
	int ringRead;
	int ringWrite;
	int ringCount;
	int prefillBytes;
	int priming;
	int stopped;
	int16_t lastSample;
} NodunoAgentAQPlay;

static void nodunoAgentAQPlayCallback(void *inUserData, AudioQueueRef inAQ, AudioQueueBufferRef inBuffer) {
	NodunoAgentAQPlay *p = (NodunoAgentAQPlay *)inUserData;
	if (!p) return;
	int want = (int)inBuffer->mAudioDataBytesCapacity;
	unsigned char *dst = (unsigned char *)inBuffer->mAudioData;

	pthread_mutex_lock(&p->mu);
	if (p->stopped) {
		pthread_mutex_unlock(&p->mu);
		return;
	}
	if (p->priming && p->ringCount >= p->prefillBytes) {
		p->priming = 0;
	}
	int got = 0;
	if (!p->priming && p->ringCount > 0) {
		got = p->ringCount < want ? p->ringCount : want;
		int first = p->ringCap - p->ringRead;
		if (first > got) first = got;
		memcpy(dst, p->ring + p->ringRead, first);
		if (got > first) {
			memcpy(dst + first, p->ring, got - first);
		}
		p->ringRead = (p->ringRead + got) % p->ringCap;
		p->ringCount -= got;
		if (got >= 2) {
			p->lastSample = *(int16_t *)(dst + got - 2);
		}
	}
	int16_t tail = p->lastSample;
	if (got < want) {
		int remBytes = want - got;
		memset(dst + got, 0, remBytes);
		int fadeSamples = remBytes / 2;
		if (fadeSamples > 32) fadeSamples = 32;
		int16_t *out16 = (int16_t *)(dst + got);
		for (int i = 0; i < fadeSamples; i++) {
			out16[i] = (int16_t)((int32_t)tail * (fadeSamples - 1 - i) / fadeSamples);
		}
		p->lastSample = 0;
		if (p->ringCount == 0) {
			p->priming = 1;
		}
	}
	pthread_mutex_unlock(&p->mu);

	inBuffer->mAudioDataByteSize = (UInt32)want;
	AudioQueueEnqueueBuffer(inAQ, inBuffer, 0, NULL);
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
	int bufBytes = (sampleRate * 2 * 20) / 1000;
	if (bufBytes < 640) bufBytes = 640;
	bufBytes &= ~1;
	p->ringCap = (sampleRate * 2 * 600) / 1000;
	if (p->ringCap < bufBytes * 16) p->ringCap = bufBytes * 16;
	p->ringCap &= ~1;
	p->prefillBytes = (sampleRate * 2 * 80) / 1000;
	p->prefillBytes &= ~1;
	p->priming = 1;
	p->ring = (unsigned char *)calloc(1, p->ringCap);
	if (!p->ring) {
		pthread_mutex_destroy(&p->mu);
		free(p);
		return NULL;
	}

	if (AudioQueueNewOutput(&fmt, nodunoAgentAQPlayCallback, p, NULL, NULL, 0, &p->queue) != noErr || !p->queue) {
		free(p->ring);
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
	for (int i = 0; i < NODUNO_AGENT_PLAY_BUFS; i++) {
		if (AudioQueueAllocateBuffer(p->queue, (UInt32)bufBytes, &p->bufs[i]) != noErr) {
			AudioQueueDispose(p->queue, true);
			free(p->ring);
			pthread_mutex_destroy(&p->mu);
			free(p);
			return NULL;
		}
		memset(p->bufs[i]->mAudioData, 0, bufBytes);
		p->bufs[i]->mAudioDataByteSize = (UInt32)bufBytes;
		AudioQueueEnqueueBuffer(p->queue, p->bufs[i], 0, NULL);
	}
	if (AudioQueueStart(p->queue, NULL) != noErr) {
		AudioQueueDispose(p->queue, true);
		free(p->ring);
		pthread_mutex_destroy(&p->mu);
		free(p);
		return NULL;
	}
	return p;
}

static void nodunoAgentWritePlay(NodunoAgentAQPlay *p, const unsigned char *data, int len) {
	if (!p || len <= 0) return;
	len &= ~1;
	if (len <= 0) return;
	pthread_mutex_lock(&p->mu);
	if (!p->stopped) {
		int maxBacklog = (p->ringCap * 6) / 10;
		if (p->ringCount + len > maxBacklog) {
			int drop = (p->ringCount + len) - (p->prefillBytes * 2);
			if (drop > p->ringCount) drop = p->ringCount;
			drop &= ~1;
			if (drop > 0) {
				p->ringRead = (p->ringRead + drop) % p->ringCap;
				p->ringCount -= drop;
			}
		}
		if (len > p->ringCap) {
			data += (len - p->ringCap);
			len = p->ringCap;
		}
		int freeSpace = p->ringCap - p->ringCount;
		if (len > freeSpace) {
			int drop = (len - freeSpace + 1) & ~1;
			p->ringRead = (p->ringRead + drop) % p->ringCap;
			p->ringCount -= drop;
		}
		int first = p->ringCap - p->ringWrite;
		if (first > len) first = len;
		memcpy(p->ring + p->ringWrite, data, first);
		if (len > first) {
			memcpy(p->ring, data + first, len - first);
		}
		p->ringWrite = (p->ringWrite + len) % p->ringCap;
		p->ringCount += len;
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
	free(p->ring);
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
