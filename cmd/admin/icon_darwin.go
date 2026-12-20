//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit -framework Foundation
#import <AppKit/AppKit.h>
#import <Foundation/Foundation.h>

static void nodunoSetDockIcon(const void *bytes, int length) {
	if (!bytes || length <= 0) return;
	@autoreleasepool {
		NSData *data = [NSData dataWithBytes:bytes length:(NSUInteger)length];
		NSImage *img = [[NSImage alloc] initWithData:data];
		if (img) {
			dispatch_async(dispatch_get_main_queue(), ^{
				[NSApplication sharedApplication].applicationIconImage = img;
			});
		}
	}
}
*/
import "C"
import "unsafe"

func setNativeDockIcon() {
	if len(iconPNG) > 0 {
		C.nodunoSetDockIcon(unsafe.Pointer(&iconPNG[0]), C.int(len(iconPNG)))
	}
}
