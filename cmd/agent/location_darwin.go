//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework CoreLocation -framework Foundation
#import <CoreLocation/CoreLocation.h>
#import <Foundation/Foundation.h>
#include <string.h>

typedef struct {
	int ok;
	double lat;
	double lon;
	double alt;
	double hAcc;
	double vAcc;
	double speed;
	double course;
	int authStatus;
	char err[256];
} NodunoLocResult;

@interface NodunoLocDelegate : NSObject <CLLocationManagerDelegate>
@property (nonatomic, assign) NodunoLocResult *res;
@property (nonatomic, assign) int done;
@end

@implementation NodunoLocDelegate
- (void)locationManager:(CLLocationManager *)manager didUpdateLocations:(NSArray<CLLocation *> *)locations {
	CLLocation *loc = locations.lastObject;
	if (!loc) return;
	self.res->ok = 1;
	self.res->lat = loc.coordinate.latitude;
	self.res->lon = loc.coordinate.longitude;
	self.res->alt = loc.altitude;
	self.res->hAcc = loc.horizontalAccuracy;
	self.res->vAcc = loc.verticalAccuracy;
	self.res->speed = loc.speed;
	self.res->course = loc.course;
	self.done = 1;
	[manager stopUpdatingLocation];
}
- (void)locationManager:(CLLocationManager *)manager didFailWithError:(NSError *)error {
	if (error) {
		strlcpy(self.res->err, [error.localizedDescription UTF8String], sizeof(self.res->err));
	}
	self.done = 1;
	[manager stopUpdatingLocation];
}
@end

static void nodunoGetCoreLocation(NodunoLocResult *res) {
	memset(res, 0, sizeof(*res));
	@autoreleasepool {
		if (![CLLocationManager locationServicesEnabled]) {
			strlcpy(res->err, "macOS Location Services are disabled in System Settings -> Privacy & Security -> Location Services", sizeof(res->err));
			return;
		}
		CLLocationManager *mgr = [[CLLocationManager alloc] init];
		CLAuthorizationStatus st = mgr.authorizationStatus;
		res->authStatus = (int)st;
		if (st == kCLAuthorizationStatusDenied || st == kCLAuthorizationStatusRestricted) {
			strlcpy(res->err, "macOS Location permission denied for Noduno Agent (enable in System Settings -> Privacy & Security -> Location Services)", sizeof(res->err));
			return;
		}
		NodunoLocDelegate *del = [[NodunoLocDelegate alloc] init];
		del.res = res;
		mgr.delegate = del;
		mgr.desiredAccuracy = kCLLocationAccuracyBest;
		if (st == kCLAuthorizationStatusNotDetermined) {
			[mgr requestWhenInUseAuthorization];
		}
		[mgr startUpdatingLocation];

		NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:8.0];
		while (!del.done && [deadline timeIntervalSinceNow] > 0) {
			[[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.1]];
		}
		[mgr stopUpdatingLocation];
		res->authStatus = (int)mgr.authorizationStatus;
		if (!res->ok && res->err[0] == '\0') {
			if (res->authStatus == kCLAuthorizationStatusNotDetermined) {
				strlcpy(res->err, "macOS Location permission not yet granted (approve prompt or enable in System Settings -> Privacy & Security -> Location Services)", sizeof(res->err));
			} else {
				strlcpy(res->err, "Timed out waiting for CoreLocation fix (ensure Wi-Fi / Location Services are enabled)", sizeof(res->err));
			}
		}
	}
}
*/
import "C"
import (
	"time"

	"noduno/internal/protocol"
)

func getDeviceLocation() protocol.LocationInfo {
	var res C.NodunoLocResult
	C.nodunoGetCoreLocation(&res)
	perm := "unknown"
	switch int(res.authStatus) {
	case 0:
		perm = "not_determined"
	case 1:
		perm = "restricted"
	case 2:
		perm = "denied"
	case 3, 4:
		perm = "granted"
	}
	if res.ok == 0 {
		return protocol.LocationInfo{
			Available:        false,
			Source:           "unavailable",
			Provider:         "CoreLocation",
			PermissionStatus: perm,
			Error:            C.GoString(&res.err[0]),
		}
	}
	src := "native_location"
	if float64(res.hAcc) > 0 && float64(res.hAcc) <= 25 {
		src = "gps"
	} else {
		src = "network"
	}
	return protocol.LocationInfo{
		Available:        true,
		Latitude:         float64(res.lat),
		Longitude:        float64(res.lon),
		AccuracyM:        float64(res.hAcc),
		AltitudeM:        float64(res.alt),
		SpeedMS:          max(0, float64(res.speed)),
		Heading:          max(0, float64(res.course)),
		Timestamp:        time.Now().UTC().Format(time.RFC3339),
		Source:           src,
		Provider:         "CoreLocation (macOS Native)",
		PermissionStatus: perm,
	}
}
