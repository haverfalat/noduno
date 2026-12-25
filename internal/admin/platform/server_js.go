package platform

import "syscall/js"

func BrowserServer() string { return js.Global().Get("location").Get("origin").String() }
