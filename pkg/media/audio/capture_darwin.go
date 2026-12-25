//go:build darwin && cgo

package audio

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AudioToolbox -framework CoreAudio -framework CoreFoundation -framework AVFoundation -framework Foundation
#import <AVFoundation/AVFoundation.h>
#import <Foundation/Foundation.h>
#include <AudioToolbox/AudioToolbox.h>
#include <CoreAudio/CoreAudio.h>
#include <CoreFoundation/CoreFoundation.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

typedef struct {
	AudioQueueRef queue;
	AudioQueueBufferRef bufs[3];
	pthread_mutex_t mu;
	unsigned char *ring;
	int ringCap;
	int ringLen;
	int stopped;
} NodunoAQCap;

static void nodunoAQCapCallback(void *inUserData, AudioQueueRef inAQ, AudioQueueBufferRef inBuffer,
	const AudioTimeStamp *inStartTime, UInt32 inNumPackets, const AudioStreamPacketDescription *inPacketDesc) {
	NodunoAQCap *cap = (NodunoAQCap *)inUserData;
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

static NodunoAQCap* nodunoAQCapStart(const char *uid, int sampleRate, int bufBytes) {
	AudioStreamBasicDescription fmt = {0};
	fmt.mSampleRate = (Float64)sampleRate;
	fmt.mFormatID = kAudioFormatLinearPCM;
	fmt.mFormatFlags = kLinearPCMFormatFlagIsSignedInteger | kLinearPCMFormatFlagIsPacked;
	fmt.mBitsPerChannel = 16;
	fmt.mChannelsPerFrame = 1;
	fmt.mBytesPerFrame = 2;
	fmt.mFramesPerPacket = 1;
	fmt.mBytesPerPacket = 2;

	NodunoAQCap *cap = (NodunoAQCap *)calloc(1, sizeof(NodunoAQCap));
	if (!cap) return NULL;
	pthread_mutex_init(&cap->mu, NULL);
	cap->ringCap = bufBytes * 16;
	cap->ring = (unsigned char *)malloc(cap->ringCap);

	OSStatus st = AudioQueueNewInput(&fmt, nodunoAQCapCallback, cap, NULL, NULL, 0, &cap->queue);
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

static int nodunoAQCapDrain(NodunoAQCap *cap, unsigned char *out, int maxLen) {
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

static void nodunoAQCapStop(NodunoAQCap *cap) {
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

static AudioDeviceID* nodunoCoreAudioListDevs(UInt32 *count, AudioDeviceID *defIn, AudioDeviceID *defOut) {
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

static int nodunoCoreAudioReadScope(AudioDeviceID id, AudioObjectPropertyScope scope, char *name, char *uid) {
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

static int nodunoCheckMacMicAuth(const char *appName, int requirePlistDesc, char *errBuf, int errCap) {
	@autoreleasepool {
		AVAuthorizationStatus st = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
		if (st == AVAuthorizationStatusAuthorized) {
			return 1;
		}
		if (st == AVAuthorizationStatusNotDetermined) {
			if (requirePlistDesc) {
				id desc = [[NSBundle mainBundle] objectForInfoDictionaryKey:@"NSMicrophoneUsageDescription"];
				if (!desc) {
					snprintf(errBuf, errCap, "macOS Microphone permission cannot be requested because %s has no NSMicrophoneUsageDescription in Info.plist.", appName);
					return 0;
				}
			}
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			__block BOOL granted = NO;
			[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL ok) {
				granted = ok;
				dispatch_semaphore_signal(sem);
			}];
			dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 30 * NSEC_PER_SEC));
			dispatch_release(sem);
			if (granted) {
				return 1;
			}
			st = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
		}
		if (st == AVAuthorizationStatusRestricted) {
			snprintf(errBuf, errCap, "Microphone access is restricted by macOS policy.");
		} else if (geteuid() == 0) {
			snprintf(errBuf, errCap, "macOS Microphone permission denied (status %ld): root LaunchDaemon cannot access Microphone under macOS TCC; run %s in the logged-in user session and grant Microphone access in System Settings -> Privacy & Security", (long)st, appName);
		} else {
			snprintf(errBuf, errCap, "Microphone permission denied. Enable %s in System Settings > Privacy & Security > Microphone.", appName);
		}
		return 0;
	}
}
*/
import "C"

import (
	"fmt"
	"strings"
	"time"
	"unsafe"
)

func CheckMacMicAuth(appName string, requirePlistDesc bool) error {
	cApp := C.CString(appName)
	defer C.free(unsafe.Pointer(cApp))
	req := C.int(0)
	if requirePlistDesc {
		req = 1
	}
	var errBuf [512]C.char
	if C.nodunoCheckMacMicAuth(cApp, req, &errBuf[0], 512) == 0 {
		return fmt.Errorf("%s", C.GoString(&errBuf[0]))
	}
	return nil
}

func ListMacDevices(includeOutputs bool) []CaptureDevice {
	var count C.UInt32
	var defIn, defOut C.AudioDeviceID
	ids := C.nodunoCoreAudioListDevs(&count, &defIn, &defOut)
	if ids == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(ids))
	var out []CaptureDevice
	for _, id := range unsafe.Slice(ids, int(count)) {
		var name, uid [512]C.char
		if C.nodunoCoreAudioReadScope(id, C.kAudioObjectPropertyScopeInput, &name[0], &uid[0]) != 0 {
			out = append(out, CaptureDevice{
				ID:      C.GoString(&uid[0]),
				Name:    C.GoString(&name[0]),
				Kind:    "input",
				Default: id == defIn,
			})
		}
	}
	if includeOutputs && MacPlaybackAvailable() {
		for _, id := range unsafe.Slice(ids, int(count)) {
			var name, uid [512]C.char
			if C.nodunoCoreAudioReadScope(id, C.kAudioObjectPropertyScopeOutput, &name[0], &uid[0]) != 0 {
				out = append(out, CaptureDevice{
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

func CaptureMacMic(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if strings.HasPrefix(deviceID, "out:") {
		outID := strings.TrimPrefix(deviceID, "out:")
		if outID == "default" {
			outID = ""
		}
		return CaptureMacPlayback(outID, sampleRate, latencyMs, stop, onPCM)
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
	cap := C.nodunoAQCapStart(cuid, C.int(sampleRate), C.int(bufBytes))
	if cap == nil {
		return fmt.Errorf("microphone capture unavailable (check macOS microphone permission)")
	}
	defer C.nodunoAQCapStop(cap)

	out := make([]byte, bufBytes*2)
	tick := time.NewTicker(time.Duration(latencyMs) * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
			n := int(C.nodunoAQCapDrain(cap, (*C.uchar)(unsafe.Pointer(&out[0])), C.int(len(out))))
			if n > 0 {
				if !onPCM(out[:n]) {
					return nil
				}
			}
		}
	}
}
