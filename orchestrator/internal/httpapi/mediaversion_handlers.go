package httpapi

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/infantilo/openmediaplatform/jobwire"
)

type mediaVersionRow struct {
	Host      string `json:"host"`
	Local     bool   `json:"local"`
	FFmpeg    string `json:"ffmpeg"`
	GStreamer string `json:"gstreamer"`
	// Known=false: Host nicht erreichbar oder Agent zu alt, um Versionen zu melden.
	Known bool `json:"known"`
}

// handleMediaVersions: GET /api/v1/admin/media-versions — ffmpeg-/GStreamer-Version je Rechner.
func handleMediaVersions(h http.Handler, sc *sysCache) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		name, _ := os.Hostname()
		ff, gst := jobwire.MediaVersions()
		rows := []mediaVersionRow{{Host: name, Local: true, FFmpeg: ff, GStreamer: gst, Known: true}}
		var hs []struct {
			ID       string `json:"id"`
			Label    string `json:"label"`
			Hostname string `json:"hostname"`
		}
		if loopbackJSON(ctx, h, r, "/api/v1/hosts", &hs) {
			ids := make([]string, 0, len(hs))
			for _, x := range hs {
				ids = append(ids, x.ID)
			}
			byID := sc.fetchAll(ids, false)
			for _, x := range hs {
				row := mediaVersionRow{Host: x.Label}
				if row.Host == "" {
					row.Host = x.Hostname
				}
				if res := byID[x.ID]; res.Err == "" {
					row.FFmpeg, row.GStreamer = res.Info.FFmpegVersion, res.Info.GStreamerVersion
					row.Known = row.FFmpeg != "" || row.GStreamer != ""
				}
				rows = append(rows, row)
			}
		}
		writeJSON(w, http.StatusOK, rows)
	}
}
