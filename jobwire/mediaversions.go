package jobwire

import (
	"context"
	"strings"
	"sync"
	"time"
)

// Versionen von ffmpeg und GStreamer des Rechners. Zwischengespeichert, weil ProbeSystem oft aufgerufen wird.
var mediaVersions struct {
	sync.Mutex
	at                time.Time
	ffmpeg, gstreamer string
}

// MediaVersions liefert die installierten Versionen ("" = Programm nicht gefunden). Container-Nodes bringen eigene mit.
func MediaVersions() (ffmpeg, gstreamer string) {
	mediaVersions.Lock()
	defer mediaVersions.Unlock()
	if !mediaVersions.at.IsZero() && time.Since(mediaVersions.at) < 10*time.Minute {
		return mediaVersions.ffmpeg, mediaVersions.gstreamer
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := runLimited(ctx, []string{"ffmpeg", "-hide_banner", "-version"})
	mediaVersions.ffmpeg = ParseFFmpegVersion(string(out))
	out, _ = runLimited(ctx, []string{"gst-inspect-1.0", "--version"})
	mediaVersions.gstreamer = ParseGStreamerVersion(string(out))
	mediaVersions.at = time.Now()
	return mediaVersions.ffmpeg, mediaVersions.gstreamer
}

// ParseFFmpegVersion liest "ffmpeg version 7.1.1 Copyright …".
func ParseFFmpegVersion(out string) string {
	f := strings.Fields(out)
	if len(f) > 2 && f[0] == "ffmpeg" && f[1] == "version" {
		return f[2]
	}
	return ""
}

// ParseGStreamerVersion liest die Zeile "GStreamer 1.24.2".
func ParseGStreamerVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "GStreamer" {
			return f[1]
		}
	}
	return ""
}
