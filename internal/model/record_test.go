package model

import "testing"

func TestParsePath(t *testing.T) {
	p := ParsePath("2497 {64500,64501} 13335")
	if PathString(p) != "2497 64500 64501 13335" || len(ParsePath("")) != 0 {
		t.Fatal(p)
	}
	if len(ParseComms("")) != 0 || len(ParseComms("1:2 3:4")) != 2 {
		t.Fatal("comms")
	}
}
