package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// QCOutput ist das Ergebnis einer Analyse (noch nicht gespeichert).
type QCOutput struct {
	Overall  string
	Findings []Finding
	Streams  json.RawMessage
	Timeline *Timeline
	Tools    map[string]string
	Profile  QCProfile
	Counts   map[string]int
	// Loudness: Lautheitsmesswerte der ersten messbaren Tonspur (Asset-Merkmal „Lautheit“), nil wenn keine Messung gelang.
	Loudness *LoudnessMeasure
}

// LoudnessMeasure sind die Messwerte nach EBU R 128 / Tech 3341 einer Tonspur.
type LoudnessMeasure struct {
	Stream           int      `json:"stream"`
	IntegratedLUFS   float64  `json:"integratedLufs"`
	LRA              *float64 `json:"lra,omitempty"`
	TruePeakDBTP     *float64 `json:"truePeakDbtp,omitempty"`
	MaxShortTermLUFS *float64 `json:"maxShortTermLufs,omitempty"`
}

type qcCtx struct {
	t        *Tools
	prof     QCProfile
	at       time.Time
	findings []Finding
	loud     *LoudnessMeasure
}

func (q *qcCtx) add(f Finding) {
	if f.Tool == "" {
		f.Tool = "ffprobe"
	}
	if f.ToolVer == "" {
		f.ToolVer = q.t.Version(f.Tool)
	}
	f.AnalyzedAt = q.at
	f.Ruleset = q.prof.Ruleset()
	if f.Message == "" && len(f.Msg) > 0 {
		f.Message = renderDE(f.Msg)
	}
	q.findings = append(q.findings, f)
}

func ptr[T any](v T) *T { return &v }

// notEvaluated: Prüfung konnte nicht ausgewertet werden. incomplete=true zählt für den Gesamtstatus (die Analyse ist
// dann unvollständig), false heißt „by design nicht gefordert / nicht verfügbar“.
func (q *qcCtx) notEvaluated(id, cat string, why []MsgPart, incomplete bool, tool string) {
	q.add(Finding{CheckID: id, Category: cat, Status: CheckNotEvaluated, Severity: SevInfo, Msg: why, Tool: tool,
		Measured: map[string]any{"incomplete": incomplete}})
}

func gs(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func gn(m map[string]any, k string) float64 {
	switch v := m[k].(type) {
	case float64:
		return v
	case string:
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	}
	return math.NaN()
}

func tagsOf(m map[string]any) map[string]any {
	t, _ := m["tags"].(map[string]any)
	return t
}

func parseFPS(s string) (Rate, bool) {
	r, err := ParseRate(s)
	return r, err == nil
}

// RunQC analysiert eine Datei. Rückgabe-Fehler (*ExecError / ctx) = Analyse nicht ausführbar; Mängel der Medien sind
// Befunde im Ergebnis. progress darf nil sein.
func (t *Tools) RunQC(ctx context.Context, file string, prof QCProfile, progress func(phase string, pct int)) (*QCOutput, error) {
	if progress == nil {
		progress = func(string, int) {}
	}
	if err := t.Discover(ctx); err != nil {
		return nil, err
	}
	if prof.TimeoutSec > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(prof.TimeoutSec)*time.Second)
		defer cancel()
	}
	q := &qcCtx{t: t, prof: prof, at: time.Now().UTC()}
	out := &QCOutput{Profile: prof, Tools: map[string]string{"ffmpeg": t.Version("ffmpeg"), "ffprobe": t.Version("ffprobe")}}

	// ---- 1. Probe ----
	progress("probe", 2)
	stdout, code, err := t.Exec().Run(ctx, t.FFprobe, []string{"-v", "error", "-count_packets", "-show_format", "-show_streams", "-show_error", "-of", "json", file}, nil)
	if err != nil {
		return nil, qcExec("probe", err)
	}
	var probe struct {
		Streams []map[string]any `json:"streams"`
		Format  map[string]any   `json:"format"`
		Error   map[string]any   `json:"error"`
	}
	jerr := json.Unmarshal(stdout, &probe)
	if code != 0 || jerr != nil || probe.Error != nil || len(probe.Streams) == 0 {
		why := P("probe.unreadable.default")
		if probe.Error != nil {
			why = P("raw", gs(probe.Error, "string")) // Meldung von ffprobe selbst (englisch)
		}
		q.add(Finding{CheckID: "container.readable", Category: CatContainer, Status: CheckFail, Severity: SevCritical,
			Msg: []MsgPart{P("probe.unreadable"), why}, Measured: map[string]any{"ffprobeExit": code}})
		q.notEvaluated("analysis.content", CatContent, M("analysis.skipped"), false, "ffmpeg")
		return q.finish(out), nil
	}
	out.Streams, _ = json.Marshal(map[string]any{"format": probe.Format, "streams": probe.Streams})

	var video map[string]any
	var audios, others []map[string]any
	nVideo := 0
	for _, s := range probe.Streams {
		switch gs(s, "codec_type") {
		case "video":
			if gs(s, "disposition") == "" {
				// attached_pic (Cover-Bild) zählt nicht als Video
				if d, ok := s["disposition"].(map[string]any); ok && gn(d, "attached_pic") == 1 {
					continue
				}
			}
			nVideo++
			if video == nil {
				video = s
			}
		case "audio":
			audios = append(audios, s)
		default:
			others = append(others, s)
		}
	}
	q.add(Finding{CheckID: "container.readable", Category: CatContainer, Status: CheckPass, Severity: SevInfo,
		Msg:      M("container.readable", len(probe.Streams)),
		Measured: map[string]any{"streams": len(probe.Streams), "probeScore": gn(probe.Format, "probe_score")}})
	fmtName := gs(probe.Format, "format_name")
	q.add(Finding{CheckID: "container.format", Category: CatContainer, Status: CheckPass, Severity: SevInfo,
		Msg:      M("container.format", gs(probe.Format, "format_long_name")),
		Measured: map[string]any{"formatName": fmtName, "duration": gn(probe.Format, "duration"), "sizeBytes": gn(probe.Format, "size"), "bitRate": gn(probe.Format, "bit_rate")}})
	ftags := tagsOf(probe.Format)
	if strings.Contains(fmtName, "mxf") {
		q.add(Finding{CheckID: "container.mxf", Category: CatContainer, Status: CheckPass, Severity: SevInfo,
			Msg:      M("container.mxf"),
			Measured: map[string]any{"operationalPattern": gs(ftags, "operational_pattern_ul"), "company": gs(ftags, "company_name"), "product": gs(ftags, "product_name"), "version": gs(ftags, "product_version")}})
	}
	if e := prof.Expect.Container; e != "" {
		st, sev, msg := CheckPass, SevInfo, M("delivery.container.ok")
		if !strings.Contains(fmtName, e) {
			st, sev, msg = CheckFail, SevMajor, M("delivery.container.bad", fmtName, e)
		}
		q.add(Finding{CheckID: "delivery.container", Category: CatDelivery, Status: st, Severity: sev, Msg: msg, Measured: map[string]any{"formatName": fmtName}, Threshold: map[string]any{"expected": e}})
	}

	// ---- Zeitachse ----
	var tl *Timeline
	vStart := 0.0
	if video != nil {
		vStart = gn(video, "start_time")
		if math.IsNaN(vStart) {
			vStart = 0
		}
		var tcs string
		var tcErr error
		tl, tcs, tcErr = timelineFromProbe(video, probe.Format)
		if tl != nil {
			switch {
			case tcs == "":
				q.add(Finding{CheckID: "container.timecode", Category: CatContainer, Status: CheckWarning, Severity: SevMinor,
					Msg: M("timecode.none")})
			case tcErr != nil:
				q.add(Finding{CheckID: "container.timecode", Category: CatContainer, Status: CheckWarning, Severity: SevMinor,
					Msg: M("timecode.bad", tcs), Measured: map[string]any{"startTimecode": tcs}})
			default:
				q.add(Finding{CheckID: "container.timecode", Category: CatContainer, Status: CheckPass, Severity: SevInfo,
					Msg: M("timecode.ok", tcs), Measured: map[string]any{"startTimecode": tcs, "dropFrame": tl.DropFrame}})
			}
			if tl.VFR {
				q.add(Finding{CheckID: "video.vfr", Category: CatVideo, Status: CheckWarning, Severity: SevMajor,
					Msg:      M("video.vfr"),
					Measured: map[string]any{"rFrameRate": gs(video, "r_frame_rate"), "avgFrameRate": gs(video, "avg_frame_rate")}})
			}
			dur := gn(video, "duration")
			if math.IsNaN(dur) {
				dur = gn(probe.Format, "duration")
			}
			expect := int64(math.Round(dur * tl.Rate.Float()))
			frames := tl.DurationFrames
			st, sev, msg := CheckPass, SevInfo, M("frames.ok", frames, gs(video, "r_frame_rate"))
			if math.Abs(float64(frames-expect)) > 1 {
				st, sev, msg = CheckWarning, SevMinor, M("frames.bad", frames, expect)
			}
			q.add(Finding{CheckID: "video.frame_count", Category: CatVideo, Status: st, Severity: sev, Msg: msg,
				Measured: map[string]any{"frames": frames, "expected": expect}})
		}
		w, h := gn(video, "width"), gn(video, "height")
		pix := gs(video, "pix_fmt")
		depth := bitDepth(pix, gn(video, "bits_per_raw_sample"))
		fo := gs(video, "field_order")
		q.add(Finding{CheckID: "video.format", Category: CatVideo, Status: CheckPass, Severity: SevInfo,
			Msg: []MsgPart{P("video.format", gs(video, "codec_name"), f0(w), f0(h), gs(video, "r_frame_rate")), scanLabel(fo)},
			Measured: map[string]any{"codec": gs(video, "codec_name"), "profile": gs(video, "profile"), "width": w, "height": h, "frameRate": gs(video, "r_frame_rate"),
				"fieldOrder": fo, "pixFmt": pix, "bitDepth": depth, "chroma": chromaOf(pix), "colorSpace": gs(video, "color_space"),
				"colorTransfer": gs(video, "color_transfer"), "colorPrimaries": gs(video, "color_primaries"), "colorRange": gs(video, "color_range")}})
		q.colorimetry(video, depth)
		q.deliveryVideo(video, w, h, fo)
		out.Timeline = tl
	} else {
		q.notEvaluated("video.format", CatVideo, M("video.none"), false, "ffprobe")
	}
	if nVideo > 1 {
		q.add(Finding{CheckID: "video.multiple", Category: CatVideo, Status: CheckWarning, Severity: SevMinor, Msg: M("video.multiple", nVideo)})
	}
	q.audioFormat(audios, others)

	// ---- A/V-Synchronität (aus Probe) ----
	q.syncChecks(video, audios, vStart)

	// ---- 2. Integrität (Decode) ----
	progress("integrity", 10)
	var decodeLines []string
	progressOut, icode, err := t.Exec().Run(ctx, t.FFmpeg, []string{"-nostdin", "-v", "error", "-progress", "pipe:1", "-i", file, "-map", "0:v?", "-map", "0:a?", "-f", "null", "-"}, func(l string) {
		if len(decodeLines) < 200 {
			decodeLines = append(decodeLines, l)
		}
	})
	if err != nil {
		return nil, qcExec("integrity", err)
	}
	short := shortfall(fmtName, declaredDuration(probe.Format, video, audios, others), decodedDuration(progressOut))
	q.integrity(decodeLines, icode, short)

	// ---- 3. Video-Analyse ----
	if video != nil && tl != nil {
		progress("video", 30)
		if err := q.videoPass(ctx, file, video, tl, vStart); err != nil {
			return nil, err
		}
		if err := q.gamutPass(ctx, file, video, tl, vStart); err != nil {
			return nil, err
		}
	}
	// ---- 4. Audio-Analyse je Spur ----
	for i, a := range audios {
		if i >= prof.MaxAudioStreams {
			q.notEvaluated("audio.analysis", CatAudio, M("audio.toomany", prof.MaxAudioStreams, len(audios)), false, "ffmpeg")
			break
		}
		progress(fmt.Sprintf("audio %d/%d", i+1, len(audios)), 55+int(40*float64(i)/float64(len(audios))))
		if err := q.audioPass(ctx, file, i, a, tl, vStart); err != nil {
			return nil, err
		}
	}
	// ---- Untertitel / Zusatzdaten ----
	q.captions(others)
	progress("done", 100)
	return q.finish(out), nil
}

func qcExec(phase string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &ExecError{Phase: phase, Msg: "Zeitlimit überschritten", Parts: M("job.timeout")}
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return &ExecError{Phase: phase, Msg: err.Error()}
}

func (q *qcCtx) finish(out *QCOutput) *QCOutput {
	sort.SliceStable(q.findings, func(i, j int) bool { return false })
	out.Findings = q.findings
	out.Loudness = q.loud
	out.Counts = map[string]int{CheckPass: 0, CheckWarning: 0, CheckFail: 0, CheckNotEvaluated: 0, "incomplete": 0}
	for _, f := range q.findings {
		out.Counts[f.Status]++
		if f.Status == CheckNotEvaluated && f.Measured["incomplete"] == true {
			out.Counts["incomplete"]++
		}
	}
	switch {
	case out.Counts[CheckFail] > 0:
		out.Overall = OverallFail
	case out.Counts["incomplete"] > 0:
		out.Overall = OverallIncomplete
	case out.Counts[CheckWarning] > 0:
		out.Overall = OverallWarning
	default:
		out.Overall = OverallPass
	}
	return out
}

func scanLabel(fo string) MsgPart {
	switch fo {
	case "progressive":
		return P("scan.progressive")
	case "tt":
		return P("scan.tt")
	case "bb":
		return P("scan.bb")
	case "tb", "bt":
		return P("scan.mixed")
	}
	return P("scan.unknown")
}

func chromaOf(pix string) string {
	for _, c := range []string{"420", "422", "444", "411", "440"} {
		if strings.Contains(pix, c) {
			return c[:1] + ":" + c[1:2] + ":" + c[2:]
		}
	}
	return ""
}

func bitDepth(pix string, raw float64) int {
	if !math.IsNaN(raw) && raw > 0 {
		return int(raw)
	}
	switch {
	case strings.Contains(pix, "p10"), strings.Contains(pix, "10le"), strings.Contains(pix, "10be"):
		return 10
	case strings.Contains(pix, "12le"), strings.Contains(pix, "12be"):
		return 12
	case pix != "":
		return 8
	}
	return 0
}

func (q *qcCtx) deliveryVideo(v map[string]any, w, h float64, fo string) {
	e := q.prof.Expect
	if e.Width > 0 || e.Height > 0 {
		ok := (e.Width == 0 || int(w) == e.Width) && (e.Height == 0 || int(h) == e.Height)
		q.deliv("delivery.resolution", ok, M("delivery.resolution", f0(w), f0(h), e.Width, e.Height), map[string]any{"width": w, "height": h}, map[string]any{"width": e.Width, "height": e.Height})
	}
	if e.FrameRate != "" {
		want, _ := ParseRate(e.FrameRate)
		got, ok := parseFPS(gs(v, "r_frame_rate"))
		q.deliv("delivery.framerate", ok && got == want, M("delivery.framerate", gs(v, "r_frame_rate"), e.FrameRate), map[string]any{"frameRate": gs(v, "r_frame_rate")}, map[string]any{"frameRate": e.FrameRate})
	}
	if len(e.VideoCodecs) > 0 {
		q.deliv("delivery.codec", contains(e.VideoCodecs, gs(v, "codec_name")), M("delivery.codec", gs(v, "codec_name"), strings.Join(e.VideoCodecs, ", ")), map[string]any{"codec": gs(v, "codec_name")}, map[string]any{"allowed": e.VideoCodecs})
	}
	if len(e.VideoProfiles) > 0 {
		got := strings.ToLower(gs(v, "profile"))
		ok := false
		for _, want := range e.VideoProfiles {
			if strings.Contains(got, strings.ToLower(want)) {
				ok = true
			}
		}
		q.deliv("delivery.video_profile", ok, M("delivery.video_profile", gs(v, "profile"), strings.Join(e.VideoProfiles, " / ")), map[string]any{"profile": gs(v, "profile")}, map[string]any{"profiles": e.VideoProfiles})
	}
	if e.Chroma != "" {
		got := chromaOf(gs(v, "pix_fmt"))
		q.deliv("delivery.chroma", got == e.Chroma, M("delivery.chroma", got, e.Chroma), map[string]any{"chroma": got}, map[string]any{"chroma": e.Chroma})
	}
	if e.VideoBitDepth > 0 {
		d := bitDepth(gs(v, "pix_fmt"), gn(v, "bits_per_raw_sample"))
		q.deliv("delivery.video_bitdepth", d >= e.VideoBitDepth, M("delivery.video_bitdepth", d, e.VideoBitDepth), map[string]any{"bitDepth": d}, map[string]any{"min": e.VideoBitDepth})
	}
	if e.FieldOrder != "" && e.FieldOrder != "any" {
		q.deliv("delivery.scan", fo == e.FieldOrder, M("delivery.scan", fo, e.FieldOrder), map[string]any{"fieldOrder": fo}, map[string]any{"fieldOrder": e.FieldOrder})
	}
}

func (q *qcCtx) deliv(id string, ok bool, msg []MsgPart, measured, threshold map[string]any) {
	st, sev := CheckPass, SevInfo
	if !ok {
		st, sev = CheckFail, SevMajor
	}
	q.add(Finding{CheckID: id, Category: CatDelivery, Status: st, Severity: sev, Msg: msg, Measured: measured, Threshold: threshold})
}

func (q *qcCtx) audioFormat(audios, others []map[string]any) {
	e := q.prof.Expect
	if len(audios) == 0 {
		q.add(Finding{CheckID: "audio.present", Category: CatAudio, Status: CheckWarning, Severity: SevMajor, Msg: M("audio.none")})
	}
	for i, a := range audios {
		idx := i
		layout := gs(a, "channel_layout")
		bits := int(gn(a, "bits_per_raw_sample"))
		if bits == 0 {
			bits = int(gn(a, "bits_per_sample"))
		}
		q.add(Finding{CheckID: "audio.format", Category: CatAudio, Status: CheckPass, Severity: SevInfo, Stream: &idx,
			Msg:      M("audio.format", i+1, gs(a, "codec_name"), gs(a, "sample_rate"), f0(gn(a, "channels")), bits),
			Measured: map[string]any{"codec": gs(a, "codec_name"), "sampleRate": gn(a, "sample_rate"), "channels": gn(a, "channels"), "bitDepth": bits, "channelLayout": layout}})
		if layout == "" || layout == "unknown" {
			q.add(Finding{CheckID: "audio.layout", Category: CatAudio, Status: CheckPass, Severity: SevInfo, Stream: &idx,
				Msg: M("audio.layout", i+1), Measured: map[string]any{"channelLayout": layout}})
		}
		if e.SampleRate > 0 {
			q.deliv("delivery.samplerate", int(gn(a, "sample_rate")) == e.SampleRate, M("delivery.samplerate", i+1, gs(a, "sample_rate"), e.SampleRate), map[string]any{"sampleRate": gn(a, "sample_rate")}, map[string]any{"sampleRate": e.SampleRate})
		}
		if e.MinBitDepth > 0 {
			q.deliv("delivery.bitdepth", bits >= e.MinBitDepth, M("delivery.bitdepth", i+1, bits, e.MinBitDepth), map[string]any{"bitDepth": bits}, map[string]any{"minBitDepth": e.MinBitDepth})
		}
	}
	if e.AudioTracks > 0 {
		q.deliv("delivery.audio_tracks", len(audios) >= e.AudioTracks, M("delivery.audio_tracks", len(audios), e.AudioTracks), map[string]any{"tracks": len(audios)}, map[string]any{"minTracks": e.AudioTracks})
	}
	if e.ExactAudioTracks > 0 {
		q.deliv("delivery.audio_tracks_exact", len(audios) == e.ExactAudioTracks, M("delivery.audio_tracks_exact", len(audios), e.ExactAudioTracks), map[string]any{"tracks": len(audios)}, map[string]any{"exact": e.ExactAudioTracks})
	}
	_ = others
}

func (q *qcCtx) syncChecks(video map[string]any, audios []map[string]any, vStart float64) {
	if video == nil || len(audios) == 0 {
		return
	}
	vDur := gn(video, "duration")
	maxOff, maxDur := q.prof.Sync.MaxStartOffsetMs, q.prof.Sync.MaxDurationMismatchMs
	for i, a := range audios {
		idx := i
		aStart := gn(a, "start_time")
		if !math.IsNaN(aStart) {
			off := (aStart - vStart) * 1000
			st, sev, msg := CheckPass, SevInfo, M("sync.start_offset", i+1, f1(off))
			switch {
			case math.Abs(off) > 5*maxOff:
				st, sev = CheckFail, SevMajor
			case math.Abs(off) > maxOff:
				st, sev = CheckWarning, SevMinor
			}
			q.add(Finding{CheckID: "sync.start_offset", Category: CatSync, Status: st, Severity: sev, Msg: msg, Stream: &idx,
				Measured: map[string]any{"offsetMs": off}, Threshold: map[string]any{"maxMs": maxOff}})
		}
		aDur := gn(a, "duration")
		if !math.IsNaN(aDur) && !math.IsNaN(vDur) {
			d := (aDur - vDur) * 1000
			st, sev, msg := CheckPass, SevInfo, M("sync.duration", i+1, f1(d))
			switch {
			case math.Abs(d) > 5*maxDur:
				st, sev = CheckFail, SevMajor
			case math.Abs(d) > maxDur:
				st, sev = CheckWarning, SevMinor
			}
			q.add(Finding{CheckID: "sync.duration_mismatch", Category: CatSync, Status: st, Severity: sev, Msg: msg, Stream: &idx,
				Measured: map[string]any{"differenceMs": d}, Threshold: map[string]any{"maxMs": maxDur}})
		}
	}
}

var truncWords = []string{"truncat", "end of file", "premature", "unexpected end", "incomplete"}
var discWords = []string{"non-monotonic", "discontinuity", "timestamp", "pts has no value", "dts"}

// shortInfo: die Datei lässt sich nur bis decoded Sekunden lesen, obwohl der Container declared Sekunden angibt.
type shortInfo struct{ declared, decoded float64 }

// declaredDuration: längste Bild-/Tonspur laut Container; ohne Angaben je Spur (Matroska) die Containerdauer — aber nur, wenn es
// keine weiteren Spuren gibt, die länger laufen dürfen (Untertitel, Daten).
func declaredDuration(format, video map[string]any, audios, others []map[string]any) float64 {
	max := 0.0
	for _, st := range append([]map[string]any{video}, audios...) {
		if d := gn(st, "duration"); d > max {
			max = d
		}
	}
	if max == 0 && len(others) == 0 {
		if d := gn(format, "duration"); d > 0 {
			max = d
		}
	}
	return max
}

// decodedDuration liest den letzten Stand aus der Ausgabe von `-progress` (0 = unbekannt).
func decodedDuration(progress []byte) float64 {
	last := 0.0
	for _, l := range strings.Split(string(progress), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "out_time_us="); ok {
			if us, err := strconv.ParseFloat(v, 64); err == nil && us > 0 {
				last = us / 1e6
			}
		}
	}
	return last
}

// shortfall meldet fehlendes Material nur bei Containern, deren Dauer im Kopf steht (MXF, MOV/MP4, Matroska) — bei TS, MP3 u. ä.
// schätzt ffprobe sie aus der Bitrate. Toleranz: 1 s bzw. 2 %.
func shortfall(formatName string, declared, decoded float64) *shortInfo {
	if !strings.Contains(formatName, "mxf") && !strings.Contains(formatName, "mov") && !strings.Contains(formatName, "matroska") {
		return nil
	}
	if decoded <= 0 || declared-decoded <= math.Max(1, declared*0.02) {
		return nil
	}
	return &shortInfo{declared: declared, decoded: decoded}
}

func (q *qcCtx) integrity(lines []string, code int, short *shortInfo) {
	if len(lines) == 0 && code == 0 && short == nil {
		q.add(Finding{CheckID: "media.decode_errors", Category: CatContainer, Status: CheckPass, Severity: SevInfo, Msg: M("decode.clean"), Tool: "ffmpeg"})
		q.add(Finding{CheckID: "container.truncation", Category: CatContainer, Status: CheckPass, Severity: SevInfo, Msg: M("trunc.none"), Tool: "ffmpeg"})
		q.add(Finding{CheckID: "sync.discontinuity", Category: CatSync, Status: CheckPass, Severity: SevInfo, Msg: M("disc.none"), Tool: "ffmpeg"})
		return
	}
	var trunc, disc, other []string
	for _, l := range lines {
		ll := strings.ToLower(l)
		switch {
		case hasAny(ll, truncWords):
			trunc = append(trunc, l)
		case hasAny(ll, discWords):
			disc = append(disc, l)
		default:
			other = append(other, l)
		}
	}
	first := func(s []string) []string {
		if len(s) > 5 {
			return s[:5]
		}
		return s
	}
	if len(other) > 0 || (code != 0 && len(trunc) == 0 && len(disc) == 0) {
		q.add(Finding{CheckID: "media.decode_errors", Category: CatContainer, Status: CheckFail, Severity: SevMajor, Tool: "ffmpeg",
			Msg: M("decode.errors", len(other)), Measured: map[string]any{"count": len(other), "exitCode": code, "first": first(other)}})
	} else {
		q.add(Finding{CheckID: "media.decode_errors", Category: CatContainer, Status: CheckPass, Severity: SevInfo, Msg: M("decode.none"), Tool: "ffmpeg"})
	}
	if short != nil {
		q.add(Finding{CheckID: "container.truncation", Category: CatContainer, Status: CheckFail, Severity: SevCritical, Tool: "ffmpeg",
			Msg:      M("trunc.short", f1(short.decoded), f1(short.declared)),
			Measured: map[string]any{"declaredSeconds": short.declared, "decodedSeconds": short.decoded}})
	} else if len(trunc) > 0 {
		q.add(Finding{CheckID: "container.truncation", Category: CatContainer, Status: CheckFail, Severity: SevCritical, Tool: "ffmpeg",
			Msg: M("trunc.found"), Measured: map[string]any{"count": len(trunc), "first": first(trunc)}})
	} else {
		q.add(Finding{CheckID: "container.truncation", Category: CatContainer, Status: CheckPass, Severity: SevInfo, Msg: M("trunc.none"), Tool: "ffmpeg"})
	}
	if len(disc) > 0 {
		q.add(Finding{CheckID: "sync.discontinuity", Category: CatSync, Status: CheckWarning, Severity: SevMajor, Tool: "ffmpeg",
			Msg: M("disc.found", len(disc)), Measured: map[string]any{"count": len(disc), "first": first(disc)}})
	} else {
		q.add(Finding{CheckID: "sync.discontinuity", Category: CatSync, Status: CheckPass, Severity: SevInfo, Msg: M("disc.none"), Tool: "ffmpeg"})
	}
}

func hasAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func (q *qcCtx) frameAt(tl *Timeline, sec, base float64) int64 {
	n := tl.Rate.FrameAtNs(int64(math.Round((sec - base) * 1e9)))
	if n < 0 {
		n = 0
	}
	if n > tl.DurationFrames {
		n = tl.DurationFrames
	}
	return n
}

func (q *qcCtx) videoPass(ctx context.Context, file string, video map[string]any, tl *Timeline, vStart float64) error {
	p := q.prof
	var filters []string
	have := func(f string) bool { return q.t.Has(f) }
	if have("blackdetect") {
		filters = append(filters, fmt.Sprintf("blackdetect=d=%g:pix_th=%g:pic_th=%g", p.Black.MinDurationS, p.Black.PixTh, p.Black.PicTh))
	}
	if have("freezedetect") {
		filters = append(filters, fmt.Sprintf("freezedetect=n=%gdB:d=%g", p.Freeze.NoiseDb, p.Freeze.MinDurationS))
	}
	if have("idet") {
		filters = append(filters, "idet")
	}
	for _, c := range []struct{ filter, id string }{{"blackdetect", "video.black"}, {"freezedetect", "video.freeze"}, {"idet", "video.scan"}} {
		if !have(c.filter) {
			q.notEvaluated(c.id, CatVideo, M("filter.missing", c.filter), true, "ffmpeg")
		}
	}
	if len(filters) == 0 {
		return nil
	}
	ip := &IntervalParser{}
	var lines []string
	_, code, err := q.t.Exec().Run(ctx, q.t.FFmpeg, []string{"-nostdin", "-v", "info", "-i", file, "-map", "0:v:0", "-vf", strings.Join(filters, ","), "-an", "-f", "null", "-"}, func(l string) {
		ip.Line(l)
		if strings.Contains(l, "idet") {
			lines = append(lines, l)
		}
	})
	if err != nil {
		return qcExec("video", err)
	}
	dur := gn(video, "duration")
	if math.IsNaN(dur) {
		dur = float64(tl.DurationFrames) / tl.Rate.Float()
	}
	ip.Finish(vStart + dur)
	if code != 0 {
		for _, c := range []string{"video.black", "video.freeze", "video.scan"} {
			q.notEvaluated(c, CatVideo, M("video.exitcode", code), true, "ffmpeg")
		}
		return nil
	}
	if have("blackdetect") {
		q.intervalFindings("video.black", CatVideo, "black", 0, ip.Black, tl, vStart, dur, p.Black.WarnAboveS, p.Black.FailAboveS, p.Black.MinDurationS, p.Black.IgnoreHeadS, p.Black.IgnoreTailS, nil, "blackdetect")
	}
	if have("freezedetect") {
		q.intervalFindings("video.freeze", CatVideo, "freeze", 0, ip.Freeze, tl, vStart, dur, p.Freeze.WarnAboveS, p.Freeze.FailAboveS, p.Freeze.MinDurationS, 0, 0, nil, "freezedetect")
	}
	if have("idet") {
		q.scanFinding(lines, gs(video, "field_order"))
	}
	return nil
}

// kind: black | freeze | silence | gamut (Bausteine label.<kind>/none.<kind>); track: Tonspur (1-basiert) oder 0.
func (q *qcCtx) intervalFindings(id, cat, kind string, track int, iv []Interval, tl *Timeline, base, total, warnAbove, failAbove, minDur, ignoreHead, ignoreTail float64, stream *int, filter string) {
	reported := 0
	for _, it := range iv {
		s, e := it.Start-base, it.End-base
		if s < ignoreHead {
			s = ignoreHead
		}
		if ignoreTail > 0 && e > total-ignoreTail {
			e = total - ignoreTail
		}
		d := e - s
		if d < minDur || d <= 0 {
			continue
		}
		reported++
		st, sev := CheckPass, SevInfo
		switch {
		case failAbove > 0 && d >= failAbove:
			st, sev = CheckFail, SevMajor
		case warnAbove > 0 && d >= warnAbove:
			st, sev = CheckWarning, SevMinor
		}
		sf, ef := q.frameAt(tl, s+base, base), q.frameAt(tl, e+base, base)
		q.add(Finding{CheckID: id, Category: cat, Status: st, Severity: sev, Stream: stream, Tool: "ffmpeg",
			Msg:        intervalMsg(kind, track, d, tl.Timecode(sf), tl.Timecode(ef), it.Open),
			Measured:   map[string]any{"durationS": round3(d), "startS": round3(s), "endS": round3(e), "toEndOfFile": it.Open, "filter": filter},
			Threshold:  map[string]any{"warnAboveS": warnAbove, "failAboveS": failAbove, "minDurationS": minDur},
			StartFrame: &sf, EndFrame: &ef})
	}
	if reported == 0 {
		q.add(Finding{CheckID: id, Category: cat, Status: CheckPass, Severity: SevInfo, Stream: stream, Tool: "ffmpeg",
			Msg: M("none."+kind, fg(minDur), track), Threshold: map[string]any{"minDurationS": minDur}})
	}
}

func intervalMsg(kind string, track int, d float64, from, to string, open bool) []MsgPart {
	label := P("label." + kind)
	if track > 0 {
		label = P("label."+kind, track)
	}
	parts := []MsgPart{label, P("interval.found", f2(d), from, to)}
	if open {
		parts = append(parts, P("interval.open"))
	}
	return parts
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

func (q *qcCtx) scanFinding(lines []string, declared string) {
	d, ok := ParseIdet(lines)
	if !ok || d.Total() == 0 {
		q.notEvaluated("video.scan", CatVideo, M("scan.none"), true, "ffmpeg")
		return
	}
	tot := float64(d.Total())
	frac := func(n int64) float64 { return float64(n) / tot }
	detected := "mixed"
	switch {
	case frac(d.Progressive) >= 0.9:
		detected = "progressive"
	case frac(d.TFF) >= 0.9:
		detected = "tt"
	case frac(d.BFF) >= 0.9:
		detected = "bb"
	}
	st, sev, msg := CheckPass, SevInfo, M("scan.detected", detected, declared)
	switch {
	case detected == "mixed":
		st, sev, msg = CheckWarning, SevMinor, M("scan.mixedcadence")
	case declared != "" && declared != "unknown" && declared != detected:
		st, sev, msg = CheckWarning, SevMinor, M("scan.mismatch", declared, detected)
	}
	q.add(Finding{CheckID: "video.scan", Category: CatVideo, Status: st, Severity: sev, Msg: msg, Tool: "ffmpeg",
		Measured: map[string]any{"declared": declared, "detected": detected, "tff": d.TFF, "bff": d.BFF, "progressive": d.Progressive, "undetermined": d.Undetermined}})
}

func (q *qcCtx) audioPass(ctx context.Context, file string, i int, a map[string]any, tl *Timeline, vStart float64) error {
	p := q.prof
	idx := i
	var filters []string
	if q.t.Has("ebur128") && p.Loudness.Enabled {
		filters = append(filters, "ebur128=peak=true")
	}
	if q.t.Has("silencedetect") {
		filters = append(filters, fmt.Sprintf("silencedetect=n=%gdB:d=%g", p.Silence.NoiseDb, p.Silence.MinDurationS))
	}
	if q.t.Has("astats") {
		filters = append(filters, "astats=metadata=0")
	}
	if len(filters) == 0 {
		q.notEvaluated("audio.analysis", CatAudio, M("audio.nofilters"), true, "ffmpeg")
		return nil
	}
	ip := &IntervalParser{}
	st := &ShortTermTracker{}
	tail := newTail(700)
	_, code, err := q.t.Exec().Run(ctx, q.t.FFmpeg, []string{"-nostdin", "-v", "info", "-i", file, "-map", fmt.Sprintf("0:a:%d", i), "-af", strings.Join(filters, ","), "-vn", "-f", "null", "-"}, func(l string) {
		ip.Line(l)
		st.Line(l)
		tail.add(l)
	})
	if err != nil {
		return qcExec(fmt.Sprintf("audio %d", i+1), err)
	}
	if code != 0 {
		q.notEvaluated("audio.analysis", CatAudio, M("audio.exitcode", i+1, code), true, "ffmpeg")
		return nil
	}
	dur := gn(a, "duration")
	if math.IsNaN(dur) {
		dur = 0
	}
	aStart := gn(a, "start_time")
	if math.IsNaN(aStart) {
		aStart = 0
	}
	ip.Finish(aStart + dur)
	lines := tail.lines()
	// Spur komplett stumm?
	wholeSilent := false
	for _, s := range ip.Silence {
		if dur > 0 && s.Dur() >= dur*0.99 {
			wholeSilent = true
		}
	}
	if q.t.Has("silencedetect") {
		if wholeSilent {
			q.add(Finding{CheckID: "audio.silence", Category: CatAudio, Status: CheckWarning, Severity: SevMinor, Stream: &idx, Tool: "ffmpeg",
				Msg:      M("audio.silent", i+1),
				Measured: map[string]any{"durationS": round3(dur), "wholeTrack": true}, Threshold: map[string]any{"noiseDb": p.Silence.NoiseDb}})
		} else if tl != nil {
			q.intervalFindings("audio.silence", CatAudio, "silence", i+1, ip.Silence, tl, vStart, dur, p.Silence.WarnAboveS, p.Silence.FailAboveS, p.Silence.MinDurationS, 0, 0, &idx, "silencedetect")
		}
	}
	if q.t.Has("astats") {
		if st, ok := ParseAstats(lines); ok && !math.IsNaN(st.PeakDB) {
			stt, sev, msg := CheckPass, SevInfo, M("audio.peak", i+1, f1(st.PeakDB))
			if st.PeakDB >= p.ClipPeakDB && !math.IsInf(st.PeakDB, -1) {
				stt, sev, msg = CheckWarning, SevMajor, M("audio.peak.clip", i+1, f1(st.PeakDB))
			}
			q.add(Finding{CheckID: "audio.clipping", Category: CatAudio, Status: stt, Severity: sev, Stream: &idx, Tool: "ffmpeg", Msg: msg,
				Measured: map[string]any{"samplePeakDb": jsonFloat(st.PeakDB), "samples": st.Samples}, Threshold: map[string]any{"clipPeakDb": p.ClipPeakDB}})
		} else {
			q.notEvaluated("audio.clipping", CatAudio, M("audio.peak.none", i+1), true, "ffmpeg")
		}
	}
	if p.Loudness.Enabled && q.t.Has("ebur128") {
		l, ok := ParseLoudness(lines)
		switch {
		case wholeSilent:
			q.notEvaluated("audio.loudness", CatAudio, M("loud.silent", i+1), false, "ffmpeg")
		case !ok || math.IsNaN(l.IntegratedLUFS) || math.IsInf(l.IntegratedLUFS, 0) || l.IntegratedLUFS <= -69.9:
			q.notEvaluated("audio.loudness", CatAudio, M("loud.unmeasurable", i+1), false, "ffmpeg")
		default:
			diff := round3(l.IntegratedLUFS - p.Loudness.TargetLUFS) // gerundet: −22,8 − (−23) darf nicht als 0,2000000000000028 über der Toleranz liegen
			stt, sev := judgeLoudness(diff, p.Loudness.WarnToleranceLU, p.Loudness.FailToleranceLU)
			if q.loud == nil {
				m := &LoudnessMeasure{Stream: i, IntegratedLUFS: round3(l.IntegratedLUFS)}
				if v, ok := optFloat(l.LRA); ok {
					m.LRA = &v
				}
				if v, ok := optFloat(l.TruePeakDBFS); ok {
					m.TruePeakDBTP = &v
				}
				if st.Valid {
					v := round3(st.Max)
					m.MaxShortTermLUFS = &v
				}
				q.loud = m
			}
			q.add(Finding{CheckID: "audio.loudness", Category: CatAudio, Status: stt, Severity: sev, Stream: &idx, Tool: "ffmpeg",
				Msg:       M("loud.integrated", i+1, f1(l.IntegratedLUFS), f1(p.Loudness.TargetLUFS), f1s(diff)),
				Measured:  map[string]any{"integratedLufs": round3(l.IntegratedLUFS), "lra": jsonFloat(l.LRA), "diffLu": round3(diff)},
				Threshold: map[string]any{"targetLufs": p.Loudness.TargetLUFS, "warnToleranceLu": p.Loudness.WarnToleranceLU, "failToleranceLu": p.Loudness.FailToleranceLU}})
			if p.Loudness.CheckShortTerm {
				switch {
				case !st.Valid:
					q.notEvaluated("audio.short_term", CatAudio, M("loud.st.none", i+1), false, "ffmpeg")
				case st.Max > p.Loudness.MaxShortTermLUFS:
					q.add(Finding{CheckID: "audio.short_term", Category: CatAudio, Status: CheckFail, Severity: SevMajor, Stream: &idx, Tool: "ffmpeg",
						Msg:      M("loud.st.over", i+1, f1(st.Max), f1(p.Loudness.MaxShortTermLUFS)),
						Measured: map[string]any{"maxShortTermLufs": round3(st.Max)}, Threshold: map[string]any{"maxShortTermLufs": p.Loudness.MaxShortTermLUFS}})
				default:
					q.add(Finding{CheckID: "audio.short_term", Category: CatAudio, Status: CheckPass, Severity: SevInfo, Stream: &idx, Tool: "ffmpeg",
						Msg:      M("loud.st.ok", i+1, f1(st.Max), f1(p.Loudness.MaxShortTermLUFS)),
						Measured: map[string]any{"maxShortTermLufs": round3(st.Max)}, Threshold: map[string]any{"maxShortTermLufs": p.Loudness.MaxShortTermLUFS}})
				}
			}
			if p.Loudness.MaxLRA > 0 && !math.IsNaN(l.LRA) && l.LRA > p.Loudness.MaxLRA {
				q.add(Finding{CheckID: "audio.lra", Category: CatAudio, Status: CheckWarning, Severity: SevMinor, Stream: &idx, Tool: "ffmpeg",
					Msg:      M("loud.lra", i+1, f1(l.LRA), f1(p.Loudness.MaxLRA)),
					Measured: map[string]any{"lra": round3(l.LRA)}, Threshold: map[string]any{"maxLra": p.Loudness.MaxLRA}})
			}
			if !math.IsNaN(l.TruePeakDBFS) && !math.IsInf(l.TruePeakDBFS, -1) {
				st, sev, msg := CheckPass, SevInfo, M("tp.ok", i+1, f1(l.TruePeakDBFS))
				if l.TruePeakDBFS > p.Loudness.MaxTruePeakDB {
					st, sev, msg = CheckFail, SevMajor, M("tp.over", i+1, f1(l.TruePeakDBFS), f1(p.Loudness.MaxTruePeakDB))
				}
				q.add(Finding{CheckID: "audio.true_peak", Category: CatAudio, Status: st, Severity: sev, Stream: &idx, Tool: "ffmpeg", Msg: msg,
					Measured: map[string]any{"truePeakDbtp": round3(l.TruePeakDBFS)}, Threshold: map[string]any{"maxDbtp": p.Loudness.MaxTruePeakDB}})
			}
		}
	}
	return nil
}

// judgeLoudness bewertet die Abweichung der Programmlautheit vom Ziel (LU): über der Fehlertoleranz Fehler, über der Warntoleranz Warnung.
func judgeLoudness(diffLU, warnTol, failTol float64) (string, string) {
	switch {
	case math.Abs(diffLU) > failTol:
		return CheckFail, SevMajor
	case math.Abs(diffLU) > warnTol:
		return CheckWarning, SevMinor
	}
	return CheckPass, SevInfo
}

// optFloat: gerundeter Wert, `ok=false` bei NaN/Unendlich.
func optFloat(f float64) (float64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return round3(f), true
}

func jsonFloat(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return round3(f)
}

func (q *qcCtx) captions(others []map[string]any) {
	var n int
	for _, s := range others {
		if t := gs(s, "codec_type"); t == "subtitle" || t == "data" {
			n++
		}
	}
	switch {
	case n > 0:
		q.add(Finding{CheckID: "content.captions", Category: CatContent, Status: CheckPass, Severity: SevInfo, Msg: M("captions.present", n), Measured: map[string]any{"streams": n}})
	case q.prof.Expect.Captions:
		q.add(Finding{CheckID: "content.captions", Category: CatContent, Status: CheckFail, Severity: SevMajor, Msg: M("captions.missing")})
	default:
		q.notEvaluated("content.captions", CatContent, M("captions.notrequired"), false, "ffprobe")
	}
}

// tail hält die letzten n Zeilen (Zusammenfassungen stehen am Ende; die Pegel-Zeilen von ebur128 dazwischen sind sehr viele).
type tailBuf struct {
	buf  []string
	n    int
	next int
	full bool
}

func newTail(n int) *tailBuf { return &tailBuf{buf: make([]string, n), n: n} }

func (t *tailBuf) add(l string) {
	t.buf[t.next] = l
	t.next++
	if t.next == t.n {
		t.next, t.full = 0, true
	}
}

func (t *tailBuf) lines() []string {
	if !t.full {
		return append([]string(nil), t.buf[:t.next]...)
	}
	return append(append([]string(nil), t.buf[t.next:]...), t.buf[:t.next]...)
}

// timelineFromProbe leitet die Zeitachse aus ffprobe-Daten ab (Rate exakt als Bruch, Bildanzahl = gezählte Videopakete,
// Start-Timecode aus Container-/Stream-Tag). tcStr ist der gelesene Timecode-Text ("" = keiner), tcErr sein Parsefehler.
func timelineFromProbe(video, format map[string]any) (tl *Timeline, tcStr string, tcErr error) {
	rate, ok := parseFPS(gs(video, "r_frame_rate"))
	if !ok {
		return nil, "", nil
	}
	frames := int64(gn(video, "nb_read_packets"))
	dur := gn(video, "duration")
	if math.IsNaN(dur) {
		dur = gn(format, "duration")
	}
	if frames <= 0 && !math.IsNaN(dur) {
		frames = int64(math.Round(dur * rate.Float()))
	}
	tl = &Timeline{Rate: rate, DurationFrames: frames}
	if avg, ok := parseFPS(gs(video, "avg_frame_rate")); ok && math.Abs(avg.Float()-rate.Float())/rate.Float() > 0.005 {
		tl.VFR = true
	}
	tcStr = gs(tagsOf(format), "timecode")
	if tcStr == "" {
		tcStr = gs(tagsOf(video), "timecode")
	}
	if tcStr != "" {
		var c int64
		var drop bool
		if c, drop, tcErr = ParseTimecode(tcStr, rate); tcErr == nil {
			tl.StartFrames, tl.DropFrame = c, drop
		}
	}
	return tl, tcStr, tcErr
}

// ProbeTimeline liest nur die Zeitachse (schnell, ohne Dekodierung) — bei der Registrierung, damit der Review sofort
// Positionen kennt, auch wenn die QC noch läuft.
func (t *Tools) ProbeTimeline(ctx context.Context, file string) (*Timeline, map[string]any, error) {
	if err := t.Discover(ctx); err != nil {
		return nil, nil, err
	}
	stdout, code, err := t.Exec().Run(ctx, t.FFprobe, []string{"-v", "error", "-count_packets", "-select_streams", "v:0", "-show_format", "-show_streams", "-of", "json", file}, nil)
	if err != nil {
		return nil, nil, qcExec("probe", err)
	}
	var probe struct {
		Streams []map[string]any `json:"streams"`
		Format  map[string]any   `json:"format"`
	}
	if code != 0 || json.Unmarshal(stdout, &probe) != nil || len(probe.Streams) == 0 {
		return nil, nil, fmt.Errorf("Datei nicht lesbar")
	}
	tl, _, _ := timelineFromProbe(probe.Streams[0], probe.Format)
	return tl, probe.Format, nil
}
