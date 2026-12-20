package main

import "syscall/js"

func browserServer() string { return js.Global().Get("location").Get("origin").String() }
