package client

import "testing"

func TestBaseURLSupportsHTTPHTTPSLANLocalhost(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:8787",
		"http://localhost:8787",
		"http://192.168.1.42:8787",
		"http://10.0.0.5:8787/",
		"http://noduno-lan.local:8787",
		"https://noduno.example.org",
		"https://noduno.example.org:8443/",
	}
	for _, u := range valid {
		c := Client{Server: u}
		if _, err := c.baseURL(); err != nil {
			t.Errorf("expected %q to be valid, got error: %v", u, err)
		}
	}

	invalid := []string{
		"",
		"ftp://192.168.1.10",
		"ws://127.0.0.1:8787",
		"https://user:pass@noduno.example.org",
		"https://noduno.example.org?foo=bar",
		"https://noduno.example.org#frag",
		"http://",
	}
	for _, u := range invalid {
		c := Client{Server: u}
		if _, err := c.baseURL(); err == nil {
			t.Errorf("expected %q to be rejected", u)
		}
	}
}
