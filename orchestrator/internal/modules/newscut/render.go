package newscut

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// RenderProfile: Ausgabeformat. Gerendert wird immer aus den Originalen, nie aus dem Proxy.
type RenderProfile struct {
	ID, Ext, PixFmt string
	// Width/Height 0 = Projektgröße.
	Width, Height int
	Codec         []string
	// MonoTracks: Ton als zwei Mono-Spuren statt einer Stereospur (MXF im Sendebetrieb; omp-channel-player erwartet Mono-Spuren).
	MonoTracks bool
}

var renderProfiles = map[string]RenderProfile{
	"preview": {ID: "preview", Ext: "mp4", PixFmt: "yuv420p", Width: 640, Height: 360,
		Codec: []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", "-f", "mp4"}},
	"mp4": {ID: "mp4", Ext: "mp4", PixFmt: "yuv420p",
		Codec: []string{"-c:v", "libx264", "-preset", "medium", "-crf", "18", "-c:a", "aac", "-b:a", "256k", "-movflags", "+faststart", "-f", "mp4"}},
	"mxf": {ID: "mxf", Ext: "mxf", PixFmt: "yuv422p", MonoTracks: true,
		Codec: []string{"-c:v", "mpeg2video", "-b:v", "50M", "-minrate", "50M", "-maxrate", "50M", "-bufsize", "17825792", "-g", "12", "-bf", "2",
			"-c:a", "pcm_s24le", "-ar", "48000", "-f", "mxf"}},
}

// samples rechnet eine Frame-Position in Abtastwerte bei 48 kHz um (gerundet).
func samples(frames int64, r review.Rate) int64 { return (frames*48000*r.Den + r.Num/2) / r.Num }

func seconds(frames int64, r review.Rate) string {
	return strconv.FormatFloat(float64(frames)*float64(r.Den)/float64(r.Num), 'f', 6, 64)
}

// buildRender baut die ffmpeg-Argumente für die Zeitleiste. Lücken sind schwarz bzw. still; Ausgabe ist progressiv.
func buildRender(d Doc, rate review.Rate, width, height int, prof RenderProfile, sources map[string]Source, out string) ([]string, error) {
	total := d.Length()
	if total == 0 {
		return nil, fmt.Errorf("%w: die Zeitleiste ist leer", ErrValidation)
	}
	if prof.Width > 0 {
		width, height = prof.Width, prof.Height
	}
	args := []string{"-nostdin", "-v", "error", "-y"}
	var graph []string
	n := 0 // Nummer des ffmpeg-Eingangs
	input := func(c Clip) (int, Source, error) {
		s, ok := sources[c.Ref]
		if !ok {
			return 0, s, fmt.Errorf("%w: Quelle %s fehlt", ErrValidation, c.Ref)
		}
		if s.Growing {
			return 0, s, fmt.Errorf("%w: „%s“ wird noch aufgenommen – Rendern erst nach Aufnahmeende", ErrValidation, s.Title)
		}
		// nur bis kurz hinter Out dekodieren; gesucht wird nicht (bildgenau auch ohne Index)
		args = append(args, "-t", seconds(c.Out+int64(rate.Num/rate.Den)+1, rate), "-i", "file:"+s.Path)
		n++
		return n - 1, s, nil
	}

	fps := fmt.Sprintf("%d/%d", rate.Num, rate.Den)
	var video []string
	pos := int64(0)
	black := func(frames int64) {
		label := fmt.Sprintf("[g%d]", len(video))
		graph = append(graph, fmt.Sprintf("color=c=black:s=%dx%d:r=%s,trim=end_frame=%d,setsar=1,format=%s%s", width, height, fps, frames, prof.PixFmt, label))
		video = append(video, label)
	}
	for _, c := range d.Track(TrackV) {
		if c.At > pos {
			black(c.At - pos)
		}
		i, s, err := input(c)
		if err != nil {
			return nil, err
		}
		chain := "setpts=PTS-STARTPTS,"
		if s.Interlaced {
			chain += "yadif=mode=0,"
		}
		label := fmt.Sprintf("[v%d]", i)
		graph = append(graph, fmt.Sprintf("[%d:v:0]%sfps=%s,trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS,"+
			"scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:-1:-1,setsar=1,format=%s%s",
			i, chain, fps, c.In, c.Out, width, height, width, height, prof.PixFmt, label))
		video = append(video, label)
		pos = c.End()
	}
	if total > pos {
		black(total - pos)
	}
	graph = append(graph, fmt.Sprintf("%sconcat=n=%d:v=1:a=0[vout]", strings.Join(video, ""), len(video)))

	graph = append(graph, fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=end_sample=%d[abase]", samples(total, rate)))
	mix := []string{"[abase]"}
	for _, c := range append(d.Track(TrackA1), d.Track(TrackA2)...) {
		i, s, err := input(c)
		if err != nil {
			return nil, err
		}
		chain := stereoSource(i, s) + fmt.Sprintf(",atrim=start_sample=%d:end_sample=%d,asetpts=N/SR/TB", samples(c.In, rate), samples(c.Out, rate))
		if c.GainDB != 0 {
			chain += ",volume=" + strconv.FormatFloat(c.GainDB, 'f', 2, 64) + "dB"
		}
		length := samples(c.Out, rate) - samples(c.In, rate)
		if c.FadeIn > 0 {
			chain += fmt.Sprintf(",afade=t=in:ss=0:ns=%d", samples(c.FadeIn, rate))
		}
		if c.FadeOut > 0 {
			ns := samples(c.FadeOut, rate)
			chain += fmt.Sprintf(",afade=t=out:ss=%d:ns=%d", length-ns, ns)
		}
		if c.At > 0 {
			chain += fmt.Sprintf(",adelay=delays=%dS:all=1", samples(c.At, rate))
		}
		label := fmt.Sprintf("[a%d]", i)
		graph = append(graph, chain+label)
		mix = append(mix, label)
	}
	graph = append(graph, fmt.Sprintf("%samix=inputs=%d:duration=first:normalize=0[aout]", strings.Join(mix, ""), len(mix)))

	maps := []string{"-map", "[vout]", "-map", "[aout]"}
	if prof.MonoTracks {
		graph = append(graph, "[aout]channelsplit=channel_layout=stereo[al][ar]")
		maps = []string{"-map", "[vout]", "-map", "[al]", "-map", "[ar]"}
	}
	args = append(append(args, "-filter_complex", strings.Join(graph, ";")), maps...)
	args = append(args, prof.Codec...)
	return append(args, out), nil
}
