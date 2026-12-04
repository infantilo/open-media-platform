package jobwire

import "testing"

func TestParseMediaVersions(t *testing.T) {
	if got := ParseFFmpegVersion("ffmpeg version 7.1.1-1+b1 Copyright (c) 2000-2025\nbuilt with gcc"); got != "7.1.1-1+b1" {
		t.Fatal(got)
	}
	if got := ParseGStreamerVersion("gst-inspect-1.0 version 1.26.2\nGStreamer 1.26.2\nhttp://x"); got != "1.26.2" {
		t.Fatal(got)
	}
	if ParseFFmpegVersion("") != "" || ParseGStreamerVersion("command not found") != "" {
		t.Fatal("leer erwartet")
	}
}
