//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AudioToolbox -framework CoreFoundation
#include <AudioToolbox/AudioToolbox.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

#define NODUNO_PLAY_BUFS 4

typedef struct {
	AudioQueueRef queue;
	AudioQueueBufferRef bufs[NODUNO_PLAY_BUFS];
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
} NodunoAQPlay;

static void nodunoAQPlayCallback(void *inUserData, AudioQueueRef inAQ, AudioQueueBufferRef inBuffer) {
	NodunoAQPlay *p = (NodunoAQPlay *)inUserData;
	if (!p) return;
	int want = (int)inBuffer->mAudioDataBytesCapacity;
	unsigned char *dst = (unsigned char *)inBuffer->mAudioData;

	pthread_mutex_lock(&p->mu);
	if (p->stopped) {
		pthread_mutex_unlock(&p->mu);
		return;
	}
	if (p->priming) {
		if (p->ringCount >= p->prefillBytes) {
			p->priming = 0;
		}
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
		// Smoothly fade to zero on underrun to avoid audible clicks/pops, then re-prime.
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

static NodunoAQPlay* nodunoOpenPlay(int sampleRate) {
	AudioStreamBasicDescription fmt = {0};
	fmt.mSampleRate = (Float64)sampleRate;
	fmt.mFormatID = kAudioFormatLinearPCM;
	fmt.mFormatFlags = kLinearPCMFormatFlagIsSignedInteger | kLinearPCMFormatFlagIsPacked;
	fmt.mBitsPerChannel = 16;
	fmt.mChannelsPerFrame = 1;
	fmt.mBytesPerFrame = 2;
	fmt.mFramesPerPacket = 1;
	fmt.mBytesPerPacket = 2;

	NodunoAQPlay *p = (NodunoAQPlay *)calloc(1, sizeof(NodunoAQPlay));
	if (!p) return NULL;
	pthread_mutex_init(&p->mu, NULL);
	// 20ms per AudioQueue buffer, 600ms ring capacity, 80ms jitter prefill.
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

	if (AudioQueueNewOutput(&fmt, nodunoAQPlayCallback, p, NULL, NULL, 0, &p->queue) != noErr || !p->queue) {
		free(p->ring);
		pthread_mutex_destroy(&p->mu);
		free(p);
		return NULL;
	}
	for (int i = 0; i < NODUNO_PLAY_BUFS; i++) {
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

static void nodunoWritePlay(NodunoAQPlay *p, const unsigned char *data, int len) {
	if (!p || len <= 0) return;
	len &= ~1;
	if (len <= 0) return;
	pthread_mutex_lock(&p->mu);
	if (!p->stopped) {
		// If backlog exceeds 360ms, trim oldest samples cleanly to keep latency low without crackling.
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

static void nodunoClosePlay(NodunoAQPlay *p) {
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
import "unsafe"

type audioPlayer struct {
	handle *C.NodunoAQPlay
}

func newAudioPlayer(sampleRate int) *audioPlayer {
	h := C.nodunoOpenPlay(C.int(sampleRate))
	if h == nil {
		return nil
	}
	return &audioPlayer{handle: h}
}

func (p *audioPlayer) Write(pcm []byte) {
	if p == nil || p.handle == nil || len(pcm) == 0 {
		return
	}
	C.nodunoWritePlay(p.handle, (*C.uchar)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)))
}

func (p *audioPlayer) Close() {
	if p != nil && p.handle != nil {
		C.nodunoClosePlay(p.handle)
		p.handle = nil
	}
}
