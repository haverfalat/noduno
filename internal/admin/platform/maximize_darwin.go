//go:build darwin && cgo

package platform

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

static void nodunoClampWindow(NSWindow *win) {
	if (!win || ![win screen]) return;
	if (([win styleMask] & NSWindowStyleMaskFullScreen) != 0) return;
	NSRect vis = [[win screen] visibleFrame];
	[win setMaxSize:vis.size];
	NSRect f = [win frame];
	BOOL changed = NO;
	if (f.size.width > vis.size.width) {
		f.size.width = vis.size.width;
		changed = YES;
	}
	if (f.size.height > vis.size.height) {
		f.size.height = vis.size.height;
		changed = YES;
	}
	if (f.origin.x < vis.origin.x) {
		f.origin.x = vis.origin.x;
		changed = YES;
	}
	if (f.origin.y < vis.origin.y) {
		f.origin.y = vis.origin.y;
		changed = YES;
	}
	if (NSMaxX(f) > NSMaxX(vis)) {
		f.origin.x = NSMaxX(vis) - f.size.width;
		changed = YES;
	}
	if (NSMaxY(f) > NSMaxY(vis)) {
		f.origin.y = NSMaxY(vis) - f.size.height;
		changed = YES;
	}
	if (changed) {
		[win setFrame:f display:YES animate:NO];
	}
}

static void nodunoInstallResizeClampObserver(void) {
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		[[NSNotificationCenter defaultCenter] addObserverForName:NSWindowDidResizeNotification
														  object:nil
														   queue:[NSOperationQueue mainQueue]
													  usingBlock:^(NSNotification *note) {
			NSWindow *w = (NSWindow *)[note object];
			nodunoClampWindow(w);
		}];
	});
}

static void nodunoMaximizeWindow(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		nodunoInstallResizeClampObserver();
		NSWindow *win = [[NSApplication sharedApplication] keyWindow];
		if (!win) {
			NSArray<NSWindow *> *wins = [[NSApplication sharedApplication] windows];
			if ([wins count] > 0) {
				win = [wins lastObject];
			}
		}
		if (win && [win screen]) {
			NSRect vis = [[win screen] visibleFrame];
			[win setMaxSize:vis.size];
			[win setFrame:vis display:YES animate:NO];
		}
	});
}
*/
import "C"

import "fyne.io/fyne/v2"

func MaximizeWindow(_ fyne.Window) {
	C.nodunoMaximizeWindow()
}
