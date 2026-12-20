//go:build windows

package main

import (
	"testing"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"golang.org/x/sys/windows"
)

func TestConsumeEndpointNameOnce(t *testing.T) {
	// Use the COM allocator expected by go-wca, even on hosts without audio devices.
	dup := windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHStrDupW")
	const want = "Speakers Ω"
	buf, err := windows.UTF16FromString(want)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 128; i++ {
		var ptr uintptr
		hr, _, _ := dup.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&ptr)))
		if hr != 0 || ptr == 0 {
			t.Fatalf("SHStrDupW failed with HRESULT %#x", hr)
		}
		var name wca.PROPVARIANT
		name.VT, name.Val = ole.VT_LPWSTR, int64(ptr)
		if got := consumeEndpointName(&name, "id"); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
		if name.Val != 0 || consumeEndpointName(&name, "id") != "id" {
			t.Fatal("device name still owns a freed pointer")
		}
	}
}
