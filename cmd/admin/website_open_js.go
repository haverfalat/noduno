package main

import (
	"net/url"
	"syscall/js"
)

func openWebsite(address *url.URL) error {
	document := js.Global().Get("document")
	link := document.Call("createElement", "a")
	link.Set("href", address.String())
	link.Set("target", "_blank")
	link.Set("rel", "noopener noreferrer")
	link.Get("style").Set("display", "none")
	document.Get("body").Call("appendChild", link)
	link.Call("click")
	link.Call("remove")
	return nil
}
