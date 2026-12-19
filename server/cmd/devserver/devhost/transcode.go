package devhost

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os/exec"
	"strconv"
	"sync"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

var (
	jobsMu sync.Mutex
	jobs   = map[string][]context.CancelFunc{}
)

func stopJob(id string) {
	jobsMu.Lock()
	cancels := jobs[id]
	delete(jobs, id)
	jobsMu.Unlock()
	for _, c := range cancels {
		c()
	}
}

var videoEncoders = map[string]string{"copy": "copy", "h264": "libx264", "hevc": "libx265", "vp9": "libvpx-vp9", "av1": "libaom-av1"}
var audioEncoders = map[string]string{"copy": "copy", "aac": "aac", "mp3": "libmp3lame", "opus": "libopus", "flac": "flac", "ac3": "ac3"}
var formats = map[string][2]string{
	"mp4": {"mp4", "video/mp4"}, "mkv": {"matroska", "video/x-matroska"}, "webm": {"webm", "video/webm"},
	"ts": {"mpegts", "video/mp2t"}, "mp3": {"mp3", "audio/mpeg"}, "aac": {"adts", "audio/aac"},
	"flac": {"flac", "audio/flac"}, "ogg": {"ogg", "audio/ogg"}, "opus": {"opus", "audio/ogg"},
}

// transcodeArgs builds ffmpeg arguments from the TranscodeBody fields only,
// as the agent does.
func transcodeArgs(p string, t *wasmserver.TranscodeBody, start, duration float64, container string) ([]string, string, error) {
	f, ok := formats[container]
	if !ok {
		return nil, "", fmt.Errorf("unsupported container %q", container)
	}
	args := []string{"-v", "error", "-nostdin"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args, "-i", p)
	if duration > 0 {
		args = append(args, "-t", strconv.FormatFloat(duration, 'f', 3, 64))
	}
	if t.VideoCodec != "" {
		if t.VideoStream != nil {
			args = append(args, "-map", fmt.Sprintf("0:%d", *t.VideoStream))
		} else {
			args = append(args, "-map", "0:v:0?")
		}
	}
	if t.AudioCodec != "" {
		if t.AudioStream != nil {
			args = append(args, "-map", fmt.Sprintf("0:%d", *t.AudioStream))
		} else {
			args = append(args, "-map", "0:a:0?")
		}
	}
	if t.VideoCodec == "" {
		args = append(args, "-vn")
	} else {
		enc, ok := videoEncoders[t.VideoCodec]
		if !ok {
			return nil, "", fmt.Errorf("unsupported video codec %q", t.VideoCodec)
		}
		args = append(args, "-c:v", enc)
		if enc != "copy" {
			if enc == "libx264" {
				args = append(args, "-preset", "veryfast", "-pix_fmt", "yuv420p")
			}
			if t.VideoBitrate > 0 {
				args = append(args, "-b:v", strconv.FormatInt(t.VideoBitrate, 10), "-maxrate", strconv.FormatInt(t.VideoBitrate, 10),
					"-bufsize", strconv.FormatInt(t.VideoBitrate*2, 10))
			}
			vf := ""
			if t.MaxWidth > 0 || t.MaxHeight > 0 {
				w, h := t.MaxWidth, t.MaxHeight
				if w <= 0 {
					w = 8192
				}
				if h <= 0 {
					h = 8192
				}
				vf = fmt.Sprintf("scale='trunc(min(%d,iw)/2)*2':'trunc(min(%d,ih)/2)*2':force_original_aspect_ratio=decrease", w, h)
			}
			if t.BurnSubtitle != nil {
				sub := fmt.Sprintf("subtitles='%s':si=%d", p, *t.BurnSubtitle)
				if vf != "" {
					vf += "," + sub
				} else {
					vf = sub
				}
			}
			if vf != "" {
				args = append(args, "-vf", vf)
			}
			if t.MaxFramerate > 0 {
				args = append(args, "-r", strconv.FormatFloat(t.MaxFramerate, 'f', 3, 64))
			}
		}
	}
	if t.AudioCodec == "" {
		args = append(args, "-an")
	} else {
		enc, ok := audioEncoders[t.AudioCodec]
		if !ok {
			return nil, "", fmt.Errorf("unsupported audio codec %q", t.AudioCodec)
		}
		args = append(args, "-c:a", enc)
		if enc != "copy" {
			if t.AudioBitrate > 0 {
				args = append(args, "-b:a", strconv.FormatInt(t.AudioBitrate, 10))
			}
			if t.AudioChannels > 0 {
				args = append(args, "-ac", strconv.Itoa(t.AudioChannels))
			}
		}
	}
	args = append(args, "-sn", "-dn")
	if container == "mp4" {
		args = append(args, "-movflags", "frag_keyframe+empty_moov+default_base_moof")
	}
	if duration > 0 && start > 0 {
		args = append(args, "-output_ts_offset", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args, "-f", f[0], "pipe:1")
	return args, f[1], nil
}

// serveTranscode streams ffmpeg output (progressive) or serves one HLS
// segment with the agent's arguments (hls.go).
func (s *Server) serveTranscode(w http.ResponseWriter, r *http.Request, t *wasmserver.TranscodeBody) {
	p, err := s.Host.CheckPath(t.Path)
	if err != nil {
		http.Error(w, err.Error(), 403)
		return
	}
	start, duration, container := t.StartSeconds, 0.0, t.Container
	if t.Output == "hls" {
		s.serveHLSSegment(w, r, p, t)
		return
	}
	args, ct, err := transcodeArgs(p, t, start, duration, container)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	jobsMu.Lock()
	jobs[t.JobID] = append(jobs[t.JobID], cancel)
	jobsMu.Unlock()
	cmd := exec.CommandContext(ctx, s.Host.FFmpeg, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if s.Host.Verbose {
		log.Printf("ffmpeg %v", args)
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, "ffmpeg: "+err.Error(), 503)
		return
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != "HEAD" {
		_, _ = io.Copy(flushWriter{w}, out)
	}
	_ = cmd.Wait()
}

type flushWriter struct{ w http.ResponseWriter }

func (f flushWriter) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if fl, ok := f.w.(http.Flusher); ok {
		fl.Flush()
	}
	return n, err
}
