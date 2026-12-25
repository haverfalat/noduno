//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <CoreAudio/CoreAudio.h>
#import <CoreAudio/AudioHardwareTapping.h>
#import <CoreAudio/CATapDescription.h>
#include <math.h>
#include <pthread.h>
#include <stdlib.h>
#include "audio_output_darwin.h"

#define NODUNO_TAP_RING 65536

struct NodunoPlaybackTap {
    AudioObjectID tap;
    AudioObjectID aggregate;
    AudioDeviceIOProcID proc;
    pthread_mutex_t lock;
    AudioStreamBasicDescription format;
    unsigned rate;
    double phase;
    double accumulator;
    unsigned averaged;
    unsigned read, written, count;
    int16_t ring[NODUNO_TAP_RING];
};

int nodunoPlaybackAvailable(void) {
    if (@available(macOS 14.2, *)) return 1;
    return 0;
}

static OSStatus playbackIO(AudioObjectID device, const AudioTimeStamp *now,
                           const AudioBufferList *input, const AudioTimeStamp *inputTime,
                           AudioBufferList *output, const AudioTimeStamp *outputTime, void *context) {
    NodunoPlaybackTap *tap = context;
    if (input == NULL || input->mNumberBuffers == 0) return noErr;
    unsigned sampleBytes = tap->format.mBitsPerChannel / 8;
    unsigned frames = UINT32_MAX;
    for (unsigned i = 0; i < input->mNumberBuffers; i++) {
        const AudioBuffer *buf = &input->mBuffers[i];
        if (!buf->mData || !buf->mNumberChannels) return noErr;
        unsigned available = buf->mDataByteSize / (sampleBytes * buf->mNumberChannels);
        if (available < frames) frames = available;
    }
    if (pthread_mutex_trylock(&tap->lock) != 0) return noErr;
    for (unsigned frame = 0; frame < frames; frame++) {
        double value = 0;
        unsigned channels = 0;
        for (unsigned i = 0; i < input->mNumberBuffers; i++) {
            const AudioBuffer *buf = &input->mBuffers[i];
            unsigned index = frame * buf->mNumberChannels;
            for (unsigned ch = 0; ch < buf->mNumberChannels; ch++) {
                if (sampleBytes == 4) {
                    float sample = ((const float *)buf->mData)[index + ch];
                    value += isfinite(sample) ? sample : 0;
                } else {
                    value += ((const int16_t *)buf->mData)[index + ch] / 32768.0;
                }
            }
            channels += buf->mNumberChannels;
        }
        tap->accumulator += value / channels;
        tap->averaged++;
        tap->phase += tap->rate;
        if (tap->phase >= tap->format.mSampleRate) {
            double mixed = tap->accumulator / tap->averaged;
            int16_t sample = (int16_t)(fmin(1.0, fmax(-1.0, mixed)) * 32767);
            do {
                tap->ring[tap->written] = sample;
                tap->written = (tap->written + 1) % NODUNO_TAP_RING;
                if (tap->count < NODUNO_TAP_RING) {
                    tap->count++;
                } else {
                    tap->read = (tap->read + 1) % NODUNO_TAP_RING;
                }
                tap->phase -= tap->format.mSampleRate;
            } while (tap->phase >= tap->format.mSampleRate);
            tap->accumulator = 0;
            tap->averaged = 0;
        }
    }
    pthread_mutex_unlock(&tap->lock);
    return noErr;
}

void nodunoStopPlayback(NodunoPlaybackTap *tap) {
    if (@available(macOS 14.2, *)) {
        if (tap->proc) {
            AudioDeviceStop(tap->aggregate, tap->proc);
            AudioDeviceDestroyIOProcID(tap->aggregate, tap->proc);
        }
        if (tap->aggregate) AudioHardwareDestroyAggregateDevice(tap->aggregate);
        if (tap->tap) AudioHardwareDestroyProcessTap(tap->tap);
        pthread_mutex_destroy(&tap->lock);
        free(tap);
    }
}

NodunoPlaybackTap *nodunoStartPlayback(const char *uid, unsigned rate, int32_t *failure) {
    *failure = kAudioHardwareUnsupportedOperationError;
    if (@available(macOS 14.2, *)) {
        @autoreleasepool {
            NodunoPlaybackTap *tap = calloc(1, sizeof(*tap));
            if (!tap) return NULL;
            pthread_mutex_init(&tap->lock, NULL);
            tap->rate = rate;
            CATapDescription *description;
            if (uid) {
                description = [[CATapDescription alloc] initExcludingProcesses:@[]
                    andDeviceUID:[NSString stringWithUTF8String:uid] withStream:0];
            } else {
                description = [[CATapDescription alloc] initMonoGlobalTapButExcludeProcesses:@[]];
            }
            description.privateTap = YES;
            description.muteBehavior = CATapUnmuted;
            NSString *tapUID = description.UUID.UUIDString;
            *failure = AudioHardwareCreateProcessTap(description, &tap->tap);
            [description release];
            if (*failure == noErr) {
                AudioObjectPropertyAddress format = {
                    kAudioTapPropertyFormat, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain
                };
                UInt32 size = sizeof(tap->format);
                *failure = AudioObjectGetPropertyData(tap->tap, &format, 0, NULL, &size, &tap->format);
            }
            if (*failure == noErr) {
                UInt32 flags = tap->format.mFormatFlags;
                int float32 = (flags & kAudioFormatFlagIsFloat) && tap->format.mBitsPerChannel == 32;
                int int16 = (flags & kAudioFormatFlagIsSignedInteger) && tap->format.mBitsPerChannel == 16;
                if (tap->format.mFormatID != kAudioFormatLinearPCM || tap->format.mSampleRate < 8000 ||
                    !(flags & kAudioFormatFlagIsPacked) || (flags & kAudioFormatFlagIsBigEndian) ||
                    (!float32 && !int16)) {
                    *failure = kAudioDeviceUnsupportedFormatError;
                }
            }
            if (*failure == noErr) {
                NSDictionary *aggregate = @{
                    @kAudioAggregateDeviceUIDKey: NSUUID.UUID.UUIDString,
                    @kAudioAggregateDeviceNameKey: @"Noduno Playback Capture",
                    @kAudioAggregateDeviceIsPrivateKey: @YES,
                    @kAudioAggregateDeviceTapAutoStartKey: @YES,
                    @kAudioAggregateDeviceTapListKey: @[@{@kAudioSubTapUIDKey: tapUID}]
                };
                *failure = AudioHardwareCreateAggregateDevice((CFDictionaryRef)aggregate, &tap->aggregate);
            }
            if (*failure == noErr) {
                *failure = AudioDeviceCreateIOProcID(tap->aggregate, playbackIO, tap, &tap->proc);
            }
            if (*failure == noErr) {
                *failure = AudioDeviceStart(tap->aggregate, tap->proc);
            }
            if (*failure == noErr) return tap;
            nodunoStopPlayback(tap);
        }
    }
    return NULL;
}

unsigned nodunoReadPlayback(NodunoPlaybackTap *tap, int16_t *out, unsigned samples) {
    pthread_mutex_lock(&tap->lock);
    unsigned n = samples < tap->count ? samples : tap->count;
    for (unsigned i = 0; i < n; i++) {
        out[i] = tap->ring[tap->read];
        tap->read = (tap->read + 1) % NODUNO_TAP_RING;
    }
    tap->count -= n;
    pthread_mutex_unlock(&tap->lock);
    return n;
}
