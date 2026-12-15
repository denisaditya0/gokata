package main

import "testing"

func TestValidateAPI(t *testing.T) {
	for _, value := range []string{
		"http://127.0.0.1:8080", "https://host.example:8443/", "http://[::1]:8080",
	} {
		if _, err := validateAPI(value); err != nil {
			t.Errorf("validateAPI(%q): %v", value, err)
		}
	}
	for _, value := range []string{
		"", "localhost:8080", "ftp://host", "http://host/api",
		"http://user:pass@host", "http://host?x=1", "http://host/#frag", "http://",
		"http://host?", "http://host#",
	} {
		if _, err := validateAPI(value); err == nil {
			t.Errorf("validateAPI(%q) should fail", value)
		}
	}
}

func TestLoopbackBind(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8081", "[::1]:8081", "localhost:8081"} {
		if !loopback(addr) {
			t.Errorf("%q should be loopback", addr)
		}
	}
	if loopback("0.0.0.0:8081") || loopback(":8081") {
		t.Error("non-loopback bind should be detected")
	}
}
