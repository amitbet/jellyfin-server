package devhost

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

// HLS segments as the agent produces them. hlsArgs mirrors
// buildTranscodeArgs in dynapp-agent shellagent/hosted/transcode.go (the
// hls branch) so segment timing matches the real host: -copyts with
// -avoid_negative_ts disabled and -max_delay 5000000 like upstream
// Jellyfin (MPEG-TS segments start at a 10 s offset; fMP4 fragments carry
// their real time through movflags=+frag_discont). The agent keeps one
// encoder per job; the dev host starts one at the requested segment for
// each request and stops it once that segment is complete.

var hlsVideoEncoders = map[string][]string{
	"copy": {"-c:v", "copy"},
	"h264": {"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p"},
	"hevc": {"-c:v", "libx265", "-preset", "veryfast", "-pix_fmt", "yuv420p"},
	"vp9":  {"-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8", "-row-mt", "1", "-pix_fmt", "yuv420p"},
	"av1":  {"-c:v", "libsvtav1", "-preset", "10", "-pix_fmt", "yuv420p"},
}

var bitmapSubtitleCodecs = map[string]bool{"hdmv_pgs_subtitle": true, "dvd_subtitle": true, "dvb_subtitle": true, "xsub": true}

type hlsBurn struct {
	index    int
	bitmap   bool
	relative int
	file     string
}

func formatSeconds(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

// planHLSBurn is the agent's planBurn (stream kind and index among
// subtitles), from ffprobe.
func (s *Server) planHLSBurn(p string, index int) (*hlsBurn, error) {
	out, err := exec.Command(s.Host.FFprobe, "-v", "quiet", "-print_format", "json", "-show_streams", p).Output()
	if err != nil {
		return nil, err
	}
	var probe struct {
		Streams []struct {
			Index     int    `json:"index"`
			CodecType string `json:"codec_type"`
			CodecName string `json:"codec_name"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return nil, err
	}
	relative := 0
	for _, st := range probe.Streams {
		if st.CodecType != "subtitle" {
			continue
		}
		if st.Index == index {
			return &hlsBurn{index: index, bitmap: bitmapSubtitleCodecs[st.CodecName], relative: relative, file: p}, nil
		}
		relative++
	}
	return nil, fmt.Errorf("burnSubtitle %d is not a subtitle stream", index)
}

// hlsArgs is the agent's buildTranscodeArgs for output "hls".
func hlsArgs(t *wasmserver.TranscodeBody, input string, burn *hlsBurn, startSegment int, segSecs float64, segFormat string) []string {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	start := float64(startSegment) * segSecs
	if start > 0 {
		seek := start
		if t.VideoCodec == "copy" {
			seek += 0.5
		}
		args = append(args, "-ss", formatSeconds(seek))
		if segFormat == "mp4" && t.VideoCodec != "" {
			args = append(args, "-noaccurate_seek")
		}
	}
	args = append(args, "-protocol_whitelist", "file,pipe", "-i", input)

	videoRef := "0:v:0"
	if t.VideoStream != nil {
		videoRef = "0:" + strconv.Itoa(*t.VideoStream)
	}
	switch t.VideoCodec {
	case "":
		args = append(args, "-vn")
	case "copy":
		args = append(args, "-map", videoRef)
	default:
		var chain []string
		if burn != nil && !burn.bitmap {
			// The agent links the media file into the job folder so no
			// host path appears in the filter graph; burn.file is that link.
			chain = append(chain, "subtitles=f="+burn.file+":si="+strconv.Itoa(burn.relative))
		}
		if t.MaxWidth > 0 || t.MaxHeight > 0 {
			w, h := t.MaxWidth, t.MaxHeight
			if w == 0 {
				w = 7680
			}
			if h == 0 {
				h = 4320
			}
			chain = append(chain, fmt.Sprintf("scale=w='min(iw,%d)':h='min(ih,%d)':force_original_aspect_ratio=decrease:force_divisible_by=2", w, h))
		}
		if burn != nil && burn.bitmap {
			graph := "[" + videoRef + "][0:" + strconv.Itoa(burn.index) + "]overlay"
			if len(chain) > 0 {
				graph += "," + strings.Join(chain, ",")
			}
			args = append(args, "-filter_complex", graph+"[vout]", "-map", "[vout]")
		} else {
			args = append(args, "-map", videoRef)
			if len(chain) > 0 {
				args = append(args, "-vf", strings.Join(chain, ","))
			}
		}
	}
	if t.VideoCodec != "" {
		args = append(args, hlsVideoEncoders[t.VideoCodec]...)
	}
	switch t.VideoCodec {
	case "h264", "hevc", "av1", "vp9":
		if t.VideoBitrate > 0 {
			rate := strconv.FormatInt(t.VideoBitrate, 10)
			args = append(args, "-b:v", rate, "-maxrate", rate, "-bufsize", strconv.FormatInt(t.VideoBitrate*2, 10))
		} else if t.VideoCodec == "h264" || t.VideoCodec == "hevc" {
			args = append(args, "-crf", "23")
		}
		if t.MaxFramerate > 0 {
			args = append(args, "-fpsmax", strconv.FormatFloat(t.MaxFramerate, 'f', -1, 64))
		}
		args = append(args, "-force_key_frames:0", "expr:gte(t,n_forced*"+strconv.FormatFloat(segSecs, 'f', -1, 64)+")")
		if t.VideoCodec == "h264" {
			args = append(args, "-sc_threshold:v:0", "0")
		}
		if t.VideoCodec == "hevc" && t.Container == "mp4" {
			args = append(args, "-tag:v", "hvc1")
		}
	}
	if t.AudioCodec == "" {
		args = append(args, "-an")
	} else {
		if t.AudioStream != nil {
			args = append(args, "-map", "0:"+strconv.Itoa(*t.AudioStream))
		} else {
			args = append(args, "-map", "0:a:0?")
		}
		args = append(args, "-c:a", audioEncoders[t.AudioCodec])
		if t.AudioBitrate > 0 {
			args = append(args, "-b:a", strconv.FormatInt(t.AudioBitrate, 10))
		}
		if t.AudioChannels > 0 {
			args = append(args, "-ac", strconv.Itoa(t.AudioChannels))
		}
	}
	args = append(args, "-sn", "-dn", "-map_chapters", "-1")
	segment := strconv.FormatFloat(segSecs, 'f', -1, 64)
	args = append(args, "-copyts", "-avoid_negative_ts", "disabled")
	if t.VideoCodec == "copy" || burn != nil {
		args = append(args, "-start_at_zero")
	}
	args = append(args, "-max_muxing_queue_size", "128", "-f", "hls", "-max_delay", "5000000", "-hls_time", segment,
		"-hls_list_size", "0", "-hls_playlist_type", "vod", "-start_number", strconv.Itoa(startSegment),
		"-hls_flags", "temp_file+independent_segments")
	if segFormat == "mp4" {
		args = append(args, "-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4", "-hls_segment_filename", "seg%d.m4s")
		if t.VideoCodec != "" {
			args = append(args, "-hls_segment_options", "movflags=+frag_discont")
		}
	} else {
		args = append(args, "-hls_segment_type", "mpegts", "-hls_segment_filename", "seg%d.ts")
	}
	return append(args, "index.m3u8")
}

// serveHLSSegment runs the agent's HLS encoder from the requested segment
// (init.mp4 for index -1) until that segment is complete and serves it.
func (s *Server) serveHLSSegment(w http.ResponseWriter, r *http.Request, p string, t *wasmserver.TranscodeBody) {
	segSecs := t.SegmentSeconds
	if segSecs <= 0 {
		segSecs = 6
	}
	segFormat := t.SegmentFormat
	if segFormat == "" {
		segFormat = t.Container
	}
	if segFormat != "mp4" {
		segFormat = "ts"
	}
	idx := t.SegmentIndex
	start := max(idx, 0)
	var burn *hlsBurn
	if t.BurnSubtitle != nil {
		b, err := s.planHLSBurn(p, *t.BurnSubtitle)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		burn = b
	}
	dir, err := os.MkdirTemp("", "devhost-hls-")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer os.RemoveAll(dir)
	if burn != nil && !burn.bitmap {
		link := filepath.Join(dir, "source"+filepath.Ext(p))
		if err := os.Symlink(p, link); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		burn.file = filepath.Base(link)
	}
	args := hlsArgs(t, p, burn, start, segSecs, segFormat)
	if s.Host.Verbose {
		log.Printf("ffmpeg %v", args)
	}
	cmd := exec.CommandContext(r.Context(), s.Host.FFmpeg, args...)
	cmd.Dir = dir
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		http.Error(w, "ffmpeg: "+err.Error(), 503)
		return
	}
	jobsMu.Lock()
	jobs[t.JobID] = append(jobs[t.JobID], func() { _ = cmd.Process.Kill() })
	jobsMu.Unlock()
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	ext := ".ts"
	if segFormat == "mp4" {
		ext = ".m4s"
	}
	// temp_file: a segment appears under its name once complete.
	want := filepath.Join(dir, "seg"+strconv.Itoa(start)+ext)
	deadline := time.After(60 * time.Second)
	ready := false
	for !ready {
		if _, err := os.Stat(want); err == nil {
			ready = true
			break
		}
		select {
		case <-exited:
			_, err := os.Stat(want)
			ready = err == nil
			if !ready {
				http.Error(w, "segment not produced: "+stderr.String(), 500)
				return
			}
		case <-deadline:
			_ = cmd.Process.Kill()
			http.Error(w, "segment timeout", 504)
			return
		case <-r.Context().Done():
			_ = cmd.Process.Kill()
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
	_ = cmd.Process.Kill()
	<-exited
	name, ct := want, "video/mp2t"
	if segFormat == "mp4" {
		ct = "video/mp4"
		if idx < 0 {
			name = filepath.Join(dir, "init.mp4")
		}
	}
	data, err := os.ReadFile(name)
	if err != nil {
		http.Error(w, "segment not produced: "+err.Error(), 500)
		return
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != "HEAD" {
		_, _ = w.Write(data)
	}
}
