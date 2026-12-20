//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AudioToolbox -framework CoreFoundation
#include <AudioToolbox/AudioToolbox.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	AudioQueueRef queue;
	pthread_mutex_t mu;
	int stopped;
	int started;
	int queued;
} NodunoAQPlay;

static void nodunoAQPlayCallback(void *inUserData, AudioQueueRef inAQ, AudioQueueBufferRef inBuffer) {
	AudioQueueFreeBuffer(inAQ, inBuffer);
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
	pthread_mutex_init(&p->mu, NULL);
	if (AudioQueueNewOutput(&fmt, nodunoAQPlayCallback, p, NULL, NULL, 0, &p->queue) != noErr || !p->queue) {
		pthread_mutex_destroy(&p->mu);
		free(p);
		return NULL;
	}
	return p;
}

static void nodunoWritePlay(NodunoAQPlay *p, const unsigned char *data, int len) {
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

static void nodunoClosePlay(NodunoAQPlay *p) {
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
