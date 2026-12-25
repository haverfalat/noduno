//go:build darwin && cgo

package audio

/*
#cgo LDFLAGS: -framework CoreAudio -framework AudioToolbox -framework CoreFoundation
#include <CoreAudio/CoreAudio.h>
#include <AudioToolbox/AudioHardwareService.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>

static AudioObjectPropertyAddress devices = {kAudioHardwarePropertyDevices,kAudioObjectPropertyScopeGlobal,0};
static AudioObjectPropertyAddress active = {kAudioHardwarePropertyDefaultOutputDevice,kAudioObjectPropertyScopeGlobal,0};
static AudioObjectPropertyAddress activeInput = {kAudioHardwarePropertyDefaultInputDevice,kAudioObjectPropertyScopeGlobal,0};
static AudioObjectPropertyAddress volume = {kAudioHardwareServiceDeviceProperty_VirtualMainVolume,kAudioObjectPropertyScopeOutput,0};
static AudioObjectPropertyAddress muteAddr = {kAudioDevicePropertyMute,kAudioObjectPropertyScopeOutput,0};

static AudioDeviceID* listOutputs(UInt32 *count,AudioDeviceID *current) {
 UInt32 bytes=0;
 if(AudioObjectGetPropertyDataSize(kAudioObjectSystemObject,&devices,0,NULL,&bytes)!=0 || bytes==0) return NULL;
 AudioDeviceID *ids=malloc(bytes);
 if(!ids) return NULL;
 if(AudioObjectGetPropertyData(kAudioObjectSystemObject,&devices,0,NULL,&bytes,ids)!=0){free(ids);return NULL;}
 *count=bytes/sizeof(AudioDeviceID);
 bytes=sizeof(*current);
 AudioObjectGetPropertyData(kAudioObjectSystemObject,&active,0,NULL,&bytes,current);
 return ids;
}
static int readOutput(AudioDeviceID id,char *name,char *uid,Float32 *level,Boolean *adjustable,UInt32 *muted,Boolean *mutable) {
 AudioObjectPropertyAddress key={kAudioDevicePropertyStreams,kAudioObjectPropertyScopeOutput,0};
 UInt32 size=0;
 if(AudioObjectGetPropertyDataSize(id,&key,0,NULL,&size)!=0 || size==0) return 0;
 key.mScope=kAudioObjectPropertyScopeGlobal;
 for(int i=0;i<2;i++){
  key.mSelector=i?kAudioDevicePropertyDeviceUID:kAudioObjectPropertyName;
  CFStringRef str=NULL;
  size=sizeof(str);
  if(AudioObjectGetPropertyData(id,&key,0,NULL,&size,&str)!=0 || !str) return 0;
  Boolean ok=CFStringGetCString(str,i?uid:name,512,kCFStringEncodingUTF8);
  CFRelease(str);
  if(!ok) return 0;
 }
 size=sizeof(*level);
 if(AudioObjectGetPropertyData(id,&volume,0,NULL,&size,level)==0)
  AudioObjectIsPropertySettable(id,&volume,adjustable);
 size=sizeof(*muted);
 if(AudioObjectGetPropertyData(id,&muteAddr,0,NULL,&size,muted)==0)
  AudioObjectIsPropertySettable(id,&muteAddr,mutable);
 return 1;
}
static int changeOutput(AudioDeviceID id, int makeDefault, int percent, int mute){
 if(percent>=0){
  Float32 level=percent/100.0f;
  if(AudioObjectSetPropertyData(id,&volume,0,NULL,sizeof(level),&level)!=0)return 0;
 }
 if(mute>=0){
  UInt32 m=(UInt32)(mute?1:0);
  if(AudioObjectSetPropertyData(id,&muteAddr,0,NULL,sizeof(m),&m)!=0)return 0;
 }
 return !makeDefault || AudioObjectSetPropertyData(kAudioObjectSystemObject,&active,0,NULL,sizeof(id),&id)==0;
}
static int changeInput(AudioDeviceID id) {
 return AudioObjectSetPropertyData(kAudioObjectSystemObject,&activeInput,0,NULL,sizeof(id),&id)==0;
}
static int readInput(AudioDeviceID id,char *name,char *uid,Float64 *rate,UInt32 *channels) {
 AudioObjectPropertyAddress key={kAudioDevicePropertyStreams,kAudioObjectPropertyScopeInput,0};
 UInt32 size=0;
 if(AudioObjectGetPropertyDataSize(id,&key,0,NULL,&size)!=0 || size==0) return 0;
 key.mScope=kAudioObjectPropertyScopeGlobal;
 for(int i=0;i<2;i++){
  key.mSelector=i?kAudioDevicePropertyDeviceUID:kAudioObjectPropertyName;
  CFStringRef str=NULL;
  size=sizeof(str);
  if(AudioObjectGetPropertyData(id,&key,0,NULL,&size,&str)!=0 || !str) return 0;
  Boolean ok=CFStringGetCString(str,i?uid:name,512,kCFStringEncodingUTF8);
  CFRelease(str);
  if(!ok) return 0;
 }
 AudioObjectPropertyAddress rateKey={kAudioDevicePropertyNominalSampleRate,kAudioObjectPropertyScopeGlobal,0};
 size=sizeof(*rate);
 if(AudioObjectGetPropertyData(id,&rateKey,0,NULL,&size,rate)!=0) *rate=44100;
 AudioObjectPropertyAddress cfgKey={kAudioDevicePropertyStreamConfiguration,kAudioObjectPropertyScopeInput,0};
 size=0;
 *channels=1;
 if(AudioObjectGetPropertyDataSize(id,&cfgKey,0,NULL,&size)==0 && size>0){
  AudioBufferList *list=(AudioBufferList *)malloc(size);
  if(list){
   if(AudioObjectGetPropertyData(id,&cfgKey,0,NULL,&size,list)==0){
    UInt32 ch=0;
    for(UInt32 i=0;i<list->mNumberBuffers;i++) ch+=list->mBuffers[i].mNumberChannels;
    if(ch>0) *channels=ch;
   }
   free(list);
  }
 }
 return 1;
}
static AudioDeviceID defaultInputID(void) {
 AudioDeviceID cur=0;
 UInt32 size=sizeof(cur);
 AudioObjectGetPropertyData(kAudioObjectSystemObject,&activeInput,0,NULL,&size,&cur);
 return cur;
}
*/
import "C"

import (
	"math"
	"noduno/pkg/protocol"
	"unsafe"
)

func outputs() ([]protocol.Output, map[string]C.AudioDeviceID) {
	var count C.UInt32
	var current C.AudioDeviceID
	ids := C.listOutputs(&count, &current)
	if ids == nil {
		return nil, nil
	}
	defer C.free(unsafe.Pointer(ids))
	var result []protocol.Output
	loopback := macPlaybackAvailable()
	lookup := map[string]C.AudioDeviceID{}
	for _, id := range unsafe.Slice(ids, int(count)) {
		var name, uid [512]C.char
		var adjustable, mutable C.Boolean
		var muted C.UInt32
		level := C.Float32(-1)
		if C.readOutput(id, &name[0], &uid[0], &level, &adjustable, &muted, &mutable) == 0 {
			continue
		}
		o := protocol.Output{ID: C.GoString(&uid[0]), Name: C.GoString(&name[0]), Default: id == current, Adjustable: adjustable != 0, Muted: muted != 0, Mutable: mutable != 0, Loopback: loopback}
		if level >= 0 && level <= 1 {
			percent := int(math.Round(float64(level) * 100))
			o.Volume = &percent
		}
		lookup[o.ID] = id
		result = append(result, o)
	}
	return result, lookup
}

func inputs() ([]protocol.InputDevice, map[string]C.AudioDeviceID) {
	var count C.UInt32
	var dummy C.AudioDeviceID
	ids := C.listOutputs(&count, &dummy)
	if ids == nil {
		return nil, nil
	}
	defer C.free(unsafe.Pointer(ids))
	current := C.defaultInputID()
	var result []protocol.InputDevice
	lookup := map[string]C.AudioDeviceID{}
	for _, id := range unsafe.Slice(ids, int(count)) {
		var name, uid [512]C.char
		var rate C.Float64
		var channels C.UInt32
		if C.readInput(id, &name[0], &uid[0], &rate, &channels) == 0 {
			continue
		}
		in := protocol.InputDevice{
			ID:         C.GoString(&uid[0]),
			Name:       C.GoString(&name[0]),
			Default:    id == current,
			Available:  true,
			SampleRate: int(rate),
			Channels:   int(channels),
		}
		lookup[in.ID] = id
		result = append(result, in)
	}
	return result, lookup
}

func State(enabled bool) protocol.AudioState {
	list, _ := outputs()
	inList, _ := inputs()
	return protocol.AudioState{Enabled: enabled, Outputs: list, Inputs: inList, GlobalPlayback: macPlaybackAvailable()}
}

func Set(s protocol.AudioSetting) bool {
	if s.Input != "" && s.Default {
		inList, inLookup := inputs()
		if !s.ValidFor(protocol.AudioState{Enabled: true, Inputs: inList}) {
			return false
		}
		return C.changeInput(inLookup[s.Input]) != 0
	}
	list, lookup := outputs()
	if !s.ValidFor(protocol.AudioState{Enabled: true, Outputs: list}) {
		return false
	}
	percent := -1
	if s.Volume != nil {
		percent = *s.Volume
	}
	mute := -1
	if s.Muted != nil {
		if *s.Muted {
			mute = 1
		} else {
			mute = 0
		}
	}
	var active C.int
	if s.Default {
		active = 1
	}
	return C.changeOutput(lookup[s.Output], active, C.int(percent), C.int(mute)) != 0
}
