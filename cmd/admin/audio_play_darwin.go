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
	int16_t *ring;
	int ringCap;     // in samples
	int ringRead;    // in samples
	int ringWrite;   // in samples
	int ringCount;   // in samples
	int targetSamp;  // ideal fill (~100ms)
	int lowSamp;     // slow-down threshold (~50ms)
	int highSamp;    // speed-up threshold (~180ms)
	int priming;
	int emptyStreak;
	int stopped;
	double fracPos;  // fractional read phase [0, 1)
	int16_t curSample;
	int16_t nextSample;
	int havePair;
} NodunoAQPlay;

static inline int16_t popSampleLocked(NodunoAQPlay *p) {
	if (p->ringCount <= 0) return 0;
	int16_t s = p->ring[p->ringRead];
	p->ringRead = (p->ringRead + 1) % p->ringCap;
	p->ringCount--;
	return s;
}

static void nodunoAQPlayCallback(void *inUserData, AudioQueueRef inAQ, AudioQueueBufferRef inBuffer) {
	NodunoAQPlay *p = (NodunoAQPlay *)inUserData;
	if (!p) return;
	int wantSamp = (int)(inBuffer->mAudioDataBytesCapacity / 2);
	int16_t *dst = (int16_t *)inBuffer->mAudioData;

	pthread_mutex_lock(&p->mu);
	if (p->stopped) {
		pthread_mutex_unlock(&p->mu);
		return;
	}
	if (p->priming) {
		if (p->ringCount >= p->targetSamp) {
			p->priming = 0;
			p->emptyStreak = 0;
		}
	}
	if (p->priming || p->ringCount == 0) {
		int16_t tail = p->curSample;
		int fade = wantSamp < 32 ? wantSamp : 32;
		for (int i = 0; i < fade; i++) {
			dst[i] = (int16_t)((int32_t)tail * (fade - 1 - i) / fade);
		}
		for (int i = fade; i < wantSamp; i++) dst[i] = 0;
		p->curSample = 0;
		p->nextSample = 0;
		p->havePair = 0;
		p->emptyStreak++;
		if (p->emptyStreak >= 3) {
			p->priming = 1;
		}
		pthread_mutex_unlock(&p->mu);
		inBuffer->mAudioDataByteSize = (UInt32)(wantSamp * 2);
		AudioQueueEnqueueBuffer(inAQ, inBuffer, 0, NULL);
		return;
	}

	p->emptyStreak = 0;
	// Smooth adaptive clock-drift compensation (+/- 0.5% max, inaudible to human ears):
	// prevents both slow underruns and hard backlog trims over long sessions.
	double step = 1.0;
	if (p->ringCount > p->highSamp) {
		double excess = (double)(p->ringCount - p->targetSamp) / (double)p->targetSamp;
		if (excess > 4.0) excess = 4.0;
		step = 1.0 + 0.002 * excess;
	} else if (p->ringCount < p->lowSamp) {
		double deficit = (double)(p->targetSamp - p->ringCount) / (double)p->targetSamp;
		if (deficit > 1.0) deficit = 1.0;
		step = 1.0 - 0.003 * deficit;
	}

	if (!p->havePair && p->ringCount >= 2) {
		p->curSample = popSampleLocked(p);
		p->nextSample = popSampleLocked(p);
		p->fracPos = 0.0;
		p->havePair = 1;
	}

	int produced = 0;
	while (produced < wantSamp && p->havePair) {
		double v = (double)p->curSample + ((double)p->nextSample - (double)p->curSample) * p->fracPos;
		if (v > 32767.0) v = 32767.0;
		if (v < -32768.0) v = -32768.0;
		dst[produced++] = (int16_t)v;
		p->fracPos += step;
		while (p->fracPos >= 1.0) {
			p->fracPos -= 1.0;
			p->curSample = p->nextSample;
			if (p->ringCount > 0) {
				p->nextSample = popSampleLocked(p);
			} else {
				p->havePair = 0;
				break;
			}
		}
	}
	if (produced < wantSamp) {
		int16_t tail = p->curSample;
		int rem = wantSamp - produced;
		int fade = rem < 32 ? rem : 32;
		for (int i = 0; i < fade; i++) {
			dst[produced + i] = (int16_t)((int32_t)tail * (fade - 1 - i) / fade);
		}
		for (int i = fade; i < rem; i++) dst[produced + i] = 0;
		p->curSample = 0;
	}
	pthread_mutex_unlock(&p->mu);

	inBuffer->mAudioDataByteSize = (UInt32)(wantSamp * 2);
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
	int bufSamp = (sampleRate * 20) / 1000;
	if (bufSamp < 320) bufSamp = 320;
	int bufBytes = bufSamp * 2;

	p->ringCap = sampleRate; // 1000ms capacity
	if (p->ringCap < bufSamp * 20) p->ringCap = bufSamp * 20;
	p->targetSamp = (sampleRate * 100) / 1000;
	p->lowSamp = (sampleRate * 50) / 1000;
	p->highSamp = (sampleRate * 180) / 1000;
	p->priming = 1;
	p->ring = (int16_t *)calloc(p->ringCap, sizeof(int16_t));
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
	if (!p || len < 2) return;
	int nSamp = len / 2;
	const int16_t *src = (const int16_t *)data;
	pthread_mutex_lock(&p->mu);
	if (!p->stopped) {
		// Only emergency-trim if network stalled >700ms; normal drift is handled smoothly by adaptive step.
		int emergencyCap = (p->ringCap * 7) / 10;
		if (p->ringCount + nSamp > emergencyCap) {
			int drop = (p->ringCount + nSamp) - p->targetSamp;
			if (drop > p->ringCount) drop = p->ringCount;
			if (drop > 0) {
				p->ringRead = (p->ringRead + drop) % p->ringCap;
				p->ringCount -= drop;
			}
		}
		if (nSamp > p->ringCap) {
			src += (nSamp - p->ringCap);
			nSamp = p->ringCap;
		}
		int freeSamp = p->ringCap - p->ringCount;
		if (nSamp > freeSamp) {
			int drop = nSamp - freeSamp;
			p->ringRead = (p->ringRead + drop) % p->ringCap;
			p->ringCount -= drop;
		}
		int first = p->ringCap - p->ringWrite;
		if (first > nSamp) first = nSamp;
		memcpy(p->ring + p->ringWrite, src, first * sizeof(int16_t));
		if (nSamp > first) {
			memcpy(p->ring, src + first, (nSamp - first) * sizeof(int16_t));
		}
		p->ringWrite = (p->ringWrite + nSamp) % p->ringCap;
		p->ringCount += nSamp;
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
