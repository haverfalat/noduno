//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AVFoundation -framework CoreMedia -framework CoreVideo -framework Foundation -Wl,-sectcreate,__TEXT,__info_plist,${SRCDIR}/Info.plist
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

typedef struct {
	char id[256];
	char name[256];
	int connected;
	int inUse;
	int has1080;
	int has720;
	int has480;
} NodunoCamInfo;

@interface NodunoCamDelegate : NSObject <AVCaptureVideoDataOutputSampleBufferDelegate>
@property (nonatomic, assign) unsigned char *latestBuf;
@property (nonatomic, assign) int latestCap;
@property (nonatomic, assign) int width;
@property (nonatomic, assign) int height;
@property (nonatomic, assign) uint64_t seq;
@end

@implementation NodunoCamDelegate
- (void)captureOutput:(AVCaptureOutput *)output didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer fromConnection:(AVCaptureConnection *)connection {
	CVImageBufferRef img = CMSampleBufferGetImageBuffer(sampleBuffer);
	if (!img) return;
	CVPixelBufferLockBaseAddress(img, kCVPixelBufferLock_ReadOnly);
	int w = (int)CVPixelBufferGetWidth(img);
	int h = (int)CVPixelBufferGetHeight(img);
	size_t bpr = CVPixelBufferGetBytesPerRow(img);
	unsigned char *base = (unsigned char *)CVPixelBufferGetBaseAddress(img);
	int need = w * h * 4;
	if (base && w > 0 && h > 0) {
		@synchronized(self) {
			if (self.latestCap < need) {
				free(self.latestBuf);
				self.latestBuf = (unsigned char *)malloc(need);
				self.latestCap = self.latestBuf ? need : 0;
			}
			if (self.latestBuf) {
				for (int y = 0; y < h; y++) {
					memcpy(self.latestBuf + y * w * 4, base + y * bpr, w * 4);
				}
				self.width = w;
				self.height = h;
				self.seq++;
			}
		}
	}
	CVPixelBufferUnlockBaseAddress(img, kCVPixelBufferLock_ReadOnly);
}
@end

static int nodunoCheckMediaAuth(AVMediaType mediaType, const char *label, char *errBuf, int errCap) {
	@autoreleasepool {
		AVAuthorizationStatus st = [AVCaptureDevice authorizationStatusForMediaType:mediaType];
		if (st == AVAuthorizationStatusAuthorized) {
			return 1;
		}
		if (st == AVAuthorizationStatusNotDetermined) {
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			__block BOOL granted = NO;
			[AVCaptureDevice requestAccessForMediaType:mediaType completionHandler:^(BOOL ok) {
				granted = ok;
				dispatch_semaphore_signal(sem);
			}];
			dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 15 * NSEC_PER_SEC));
			if (granted) return 1;
			st = [AVCaptureDevice authorizationStatusForMediaType:mediaType];
		}
		if (geteuid() == 0) {
			snprintf(errBuf, errCap, "macOS %s permission denied (status %ld): root LaunchDaemon cannot access %s under macOS TCC; run the agent in the logged-in user session and grant %s access in System Settings -> Privacy & Security", label, (long)st, label, label);
		} else {
			snprintf(errBuf, errCap, "macOS %s permission denied (status %ld): grant %s access in System Settings -> Privacy & Security", label, (long)st, label);
		}
		return 0;
	}
}

static int nodunoCheckMicAuth(char *errBuf, int errCap) {
	return nodunoCheckMediaAuth(AVMediaTypeAudio, "Microphone", errBuf, errCap);
}

static int nodunoListCameras(NodunoCamInfo *out, int maxCount) {
	@autoreleasepool {
		AVCaptureDeviceDiscoverySession *ds = [AVCaptureDeviceDiscoverySession
			discoverySessionWithDeviceTypes:@[AVCaptureDeviceTypeBuiltInWideAngleCamera, AVCaptureDeviceTypeExternal]
			mediaType:AVMediaTypeVideo
			position:AVCaptureDevicePositionUnspecified];
		NSArray<AVCaptureDevice *> *devs = ds.devices;
		int count = 0;
		for (AVCaptureDevice *d in devs) {
			if (count >= maxCount) break;
			strlcpy(out[count].id, [d.uniqueID UTF8String], sizeof(out[count].id));
			strlcpy(out[count].name, [d.localizedName UTF8String], sizeof(out[count].name));
			out[count].connected = d.isConnected ? 1 : 0;
			out[count].inUse = d.isInUseByAnotherApplication ? 1 : 0;
			out[count].has1080 = [d supportsAVCaptureSessionPreset:AVCaptureSessionPreset1920x1080] ? 1 : 0;
			out[count].has720 = [d supportsAVCaptureSessionPreset:AVCaptureSessionPreset1280x720] ? 1 : 0;
			out[count].has480 = [d supportsAVCaptureSessionPreset:AVCaptureSessionPreset640x480] ? 1 : 0;
			count++;
		}
		return count;
	}
}

typedef struct {
	void *session;
	void *delegate;
	void *queue;
} NodunoCamHandle;

static NodunoCamHandle* nodunoOpenCamera(const char *uid, int reqW, int reqH, char *errBuf, int errCap) {
	@autoreleasepool {
		if (!nodunoCheckMediaAuth(AVMediaTypeVideo, "Camera", errBuf, errCap)) {
			return NULL;
		}
		AVCaptureDevice *dev = [AVCaptureDevice deviceWithUniqueID:[NSString stringWithUTF8String:uid]];
		if (!dev) {
			strlcpy(errBuf, "camera device not found", errCap);
			return NULL;
		}
		NSError *err = nil;
		AVCaptureDeviceInput *input = [AVCaptureDeviceInput deviceInputWithDevice:dev error:&err];
		if (!input) {
			if (err) {
				NSString *reason = err.localizedFailureReason ?: @"";
				snprintf(errBuf, errCap, "%s (code %ld%s%s)",
					[err.localizedDescription UTF8String],
					(long)err.code,
					reason.length > 0 ? ": " : "",
					reason.length > 0 ? [reason UTF8String] : "");
			} else {
				strlcpy(errBuf, "camera access denied or busy", errCap);
			}
			return NULL;
		}
		AVCaptureSession *session = [[AVCaptureSession alloc] init];
		[session beginConfiguration];
		AVCaptureSessionPreset wanted = AVCaptureSessionPreset1280x720;
		if (reqW >= 1920 || reqH >= 1080) {
			wanted = AVCaptureSessionPreset1920x1080;
		} else if (reqW >= 1280 || reqH >= 720) {
			wanted = AVCaptureSessionPreset1280x720;
		} else if (reqW >= 640 || reqH >= 480) {
			wanted = AVCaptureSessionPreset640x480;
		} else {
			wanted = AVCaptureSessionPreset352x288;
		}
		if ([session canSetSessionPreset:wanted]) {
			session.sessionPreset = wanted;
		} else if ([session canSetSessionPreset:AVCaptureSessionPreset1280x720]) {
			session.sessionPreset = AVCaptureSessionPreset1280x720;
		} else if ([session canSetSessionPreset:AVCaptureSessionPreset640x480]) {
			session.sessionPreset = AVCaptureSessionPreset640x480;
		} else if ([session canSetSessionPreset:AVCaptureSessionPresetMedium]) {
			session.sessionPreset = AVCaptureSessionPresetMedium;
		}
		if (![session canAddInput:input]) {
			[session commitConfiguration];
			strlcpy(errBuf, "cannot add camera input", errCap);
			return NULL;
		}
		[session addInput:input];

		NodunoCamDelegate *del = [[NodunoCamDelegate alloc] init];
		AVCaptureVideoDataOutput *output = [[AVCaptureVideoDataOutput alloc] init];
		output.alwaysDiscardsLateVideoFrames = YES;
		output.videoSettings = @{(id)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA)};
		dispatch_queue_t q = dispatch_queue_create("io.noduno.camera", DISPATCH_QUEUE_SERIAL);
		[output setSampleBufferDelegate:del queue:q];
		if (![session canAddOutput:output]) {
			[session commitConfiguration];
			strlcpy(errBuf, "cannot add camera output", errCap);
			return NULL;
		}
		[session addOutput:output];
		[session commitConfiguration];
		[session startRunning];

		NodunoCamHandle *h = (NodunoCamHandle *)calloc(1, sizeof(NodunoCamHandle));
		h->session = (void *)CFBridgingRetain(session);
		h->delegate = (void *)CFBridgingRetain(del);
		h->queue = (void *)CFBridgingRetain(q);
		return h;
	}
}

static int nodunoReadCameraFrame(NodunoCamHandle *h, uint64_t *seq, int *w, int *hOut, unsigned char **bufOut, int *capOut) {
	if (!h) return 0;
	NodunoCamDelegate *del = (__bridge NodunoCamDelegate *)h->delegate;
	@synchronized(del) {
		if (del.seq == *seq || !del.latestBuf || del.width <= 0 || del.height <= 0) return 0;
		int need = del.width * del.height * 4;
		if (*capOut < need) {
			free(*bufOut);
			*bufOut = (unsigned char *)malloc(need);
			*capOut = *bufOut ? need : 0;
		}
		if (!*bufOut) return 0;
		memcpy(*bufOut, del.latestBuf, need);
		*w = del.width;
		*hOut = del.height;
		*seq = del.seq;
		return 1;
	}
}

static void nodunoCloseCamera(NodunoCamHandle *h) {
	if (!h) return;
	@autoreleasepool {
		AVCaptureSession *session = (__bridge AVCaptureSession *)h->session;
		[session stopRunning];
		NodunoCamDelegate *del = (__bridge NodunoCamDelegate *)h->delegate;
		if (del.latestBuf) free(del.latestBuf);
		CFRelease(h->session);
		CFRelease(h->delegate);
		CFRelease(h->queue);
		free(h);
	}
}
*/
import "C"

import (
	"fmt"
	"image"
	"os/exec"
	"time"
	"unsafe"

	"noduno/internal/protocol"
)

func checkMacMicAuth() error {
	var errBuf [512]C.char
	if C.nodunoCheckMicAuth(&errBuf[0], 512) == 0 {
		return fmt.Errorf("%s", C.GoString(&errBuf[0]))
	}
	return nil
}

func bgraToRGBA(w, h int, bgra []byte) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	n := min(len(bgra), len(img.Pix))
	for i := 0; i+3 < n; i += 4 {
		img.Pix[i] = bgra[i+2]
		img.Pix[i+1] = bgra[i+1]
		img.Pix[i+2] = bgra[i]
		img.Pix[i+3] = 255
	}
	return img
}

func listCameras() []protocol.CameraDevice {
	var raw [16]C.NodunoCamInfo
	n := int(C.nodunoListCameras(&raw[0], 16))
	out := make([]protocol.CameraDevice, 0, n)
	for i := 0; i < n; i++ {
		status := "available"
		if raw[i].connected == 0 {
			status = "disconnected"
		} else if raw[i].inUse != 0 {
			status = "busy"
		}
		var caps []string
		if raw[i].has1080 != 0 {
			caps = append(caps, "1920x1080")
		}
		if raw[i].has720 != 0 {
			caps = append(caps, "1280x720")
		}
		if raw[i].has480 != 0 {
			caps = append(caps, "640x480")
		}
		if len(caps) == 0 {
			caps = append(caps, "Standard")
		}
		caps = append(caps, "up to 60 FPS")
		out = append(out, protocol.CameraDevice{
			ID:           C.GoString(&raw[i].id[0]),
			Name:         C.GoString(&raw[i].name[0]),
			Status:       status,
			Capabilities: caps,
		})
	}
	return out
}

func streamCamera(deviceID string, reqW, reqH, fps int, quality func() int, stop <-chan struct{}, onFrame func(w, h int, data []byte, isJPEG bool) bool) error {
	cid := C.CString(deviceID)
	defer C.free(unsafe.Pointer(cid))
	var errBuf [512]C.char
	handle := C.nodunoOpenCamera(cid, C.int(reqW), C.int(reqH), &errBuf[0], 512)
	if handle == nil {
		return fmt.Errorf("%s", C.GoString(&errBuf[0]))
	}
	defer C.nodunoCloseCamera(handle)

	var buf *C.uchar
	var bufCap C.int
	defer func() {
		if buf != nil {
			C.free(unsafe.Pointer(buf))
		}
	}()

	tick := time.NewTicker(time.Second / time.Duration(max(1, fps)))
	defer tick.Stop()
	var seq C.uint64_t
	var w, h C.int

	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
			if C.nodunoReadCameraFrame(handle, &seq, &w, &h, &buf, &bufCap) != 0 {
				slice := unsafe.Slice((*byte)(unsafe.Pointer(buf)), int(w)*int(h)*4)
				if !onFrame(int(w), int(h), slice, false) {
					return nil
				}
			}
		}
	}
}

func notifyCameraActive(_ string, active bool) {
	msg := "Institutional camera session ended."
	if active {
		msg = "An authorized administrator started a camera preview."
	}
	_ = exec.Command("osascript", "-e", fmt.Sprintf(`display notification %q with title "Noduno"`, msg)).Start()
}
