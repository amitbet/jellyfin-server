// Port of the job bookkeeping in MediaBrowser.MediaEncoding/Transcoding/
// TranscodeManager.cs (KillTranscodingJobs, OnTranscodeBeginRequest,
// PingTranscodingJob) and Jellyfin.Api/Controllers/HlsSegmentController.cs
// (StopEncodingProcess and the legacy segment routes).
//
// The host owns the ffmpeg processes (one per job id, stopped after 60 s
// without requests); this file only remembers which host jobs belong to a
// play session / device so they can be stopped early.
//
// Cross-package API (stable):
//
//	media.OnPlaybackStopped(playSessionID string)   Playstate "Stopped" handlers call it
//	media.StopDeviceTranscodes(deviceID string)     session end / logout
package media

import (
	"net/http"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	jf.Route("DELETE", "/Videos/ActiveEncodings", jf.Authenticated, stopEncodingProcess)
	jf.Route("GET", "/Audio/{itemId}/hls/{segmentId}/{file}", jf.Anonymous, hlsAudioSegmentLegacy)
	jf.Route("GET", "/Videos/{itemId}/hls/{playlistId}/{file}", jf.Anonymous, hlsVideoLegacy)
	library.PlaybackStoppedHook = stopPlayback
	library.PlaybackStartedHook = func(id string) { delete(stoppedSessions, strings.ToLower(strings.TrimSpace(id))) }
	library.PlaybackPingHook = func(playSessionID string) {
		if j := jobFor(playSessionID); j != nil {
			j.lastUsed = time.Now()
		}
	}
	jf.OnSessionEnded(func(s *jf.Session) {
		if s != nil && s.DeviceID != "" {
			StopDeviceTranscodes(s.DeviceID)
		}
	})
}

// transcodeJob is one host job (TranscodingJob).
type transcodeJob struct {
	id            string
	playSessionID string
	deviceID      string
	itemID        string
	audioOnly     bool
	kind          string // "Progressive" | "Hls"
	source        *model.MediaSourceInfo
	lastUsed      time.Time
}

var jobs = map[string]*transcodeJob{}

// stopHostJob asks the host to end a job (replaceable in tests).
var stopHostJob = func(id string) error { return wasmserver.Media.StopTranscode(id) }

func registerJob(j *transcodeJob) {
	j.lastUsed = time.Now()
	jobs[j.id] = j
	// Forget jobs the host has already reaped (60 s idle).
	for id, x := range jobs {
		if time.Since(x.lastUsed) > 10*time.Minute {
			delete(jobs, id)
		}
	}
}

// jobFor returns the newest job of a play session (TranscodeManager.GetTranscodingJob).
func jobFor(playSessionID string) *transcodeJob {
	if playSessionID == "" {
		return nil
	}
	var best *transcodeJob
	for _, j := range jobs {
		if j.playSessionID == playSessionID && (best == nil || j.lastUsed.After(best.lastUsed)) {
			best = j
		}
	}
	return best
}

// killJobs is TranscodeManager.KillTranscodingJobs(deviceId, playSessionId).
func killJobs(match func(*transcodeJob) bool) {
	for id, j := range jobs {
		if match(j) {
			if err := stopHostJob(id); err != nil {
				wasmserver.Log("warn", "Could not stop playback encoder", j.kind, err.Error())
				continue
			}
			wasmserver.Log("info", "Stopped playback encoder", j.kind)
			delete(jobs, id)
			if j.deviceID != "" {
				_ = jf.ClearTranscodingInfo(j.deviceID)
			}
		}
	}
}

// A late segment after a final stop must not start FFmpeg again. Keep
// this bounded and separate from ActiveEncodings (also used for seeks).
var stoppedSessions = map[string]time.Time{}

func recentlyStopped(id string) bool {
	return id != "" && time.Now().Before(stoppedSessions[strings.ToLower(id)])
}

func rememberStop(id string) {
	if id == "" {
		return
	}
	now := time.Now()
	for k, until := range stoppedSessions {
		if !now.Before(until) || len(stoppedSessions) >= 256 {
			delete(stoppedSessions, k)
		}
	}
	stoppedSessions[strings.ToLower(id)] = now.Add(time.Minute)
}

func stopPlayback(deviceID, session, itemID string) {
	rememberStop(session)
	killJobs(func(j *transcodeJob) bool {
		if session != "" && j.playSessionID != "" {
			return strings.EqualFold(j.playSessionID, session)
		}
		// Some clients omit the session on the stream or stop report.
		if deviceID == "" || !strings.EqualFold(deviceID, j.deviceID) || (itemID != "" && itemID != j.itemID) {
			return false
		}
		rememberStop(j.playSessionID)
		return true
	})
}

// OnPlaybackStopped stops all variants of the play session.
func OnPlaybackStopped(playSessionID string) {
	stopPlayback("", playSessionID, "")
}

// StopDeviceTranscodes stops every transcode of a device.
func StopDeviceTranscodes(deviceID string) {
	if deviceID == "" {
		return
	}
	killJobs(func(j *transcodeJob) bool { return strings.EqualFold(j.deviceID, deviceID) })
}

// stopEncodingProcess is HlsSegmentController.StopEncodingProcess.
func stopEncodingProcess(c *jf.Ctx) (*wasmserver.Response, error) {
	deviceID := c.Query("deviceId")
	if deviceID == "" {
		deviceID = deviceIDOf(c)
	}
	playSessionID := c.Query("playSessionId")
	if playSessionID == "" && (deviceID == "" || !strings.EqualFold(deviceID, deviceIDOf(c))) {
		return nil, jf.BadRequest("playSessionId is required for another device")
	}
	killJobs(func(j *transcodeJob) bool {
		if playSessionID != "" && j.playSessionID != "" {
			return strings.EqualFold(j.playSessionID, playSessionID) && (deviceID == "" || j.deviceID == "" || strings.EqualFold(j.deviceID, deviceID))
		}
		return deviceID != "" && strings.EqualFold(deviceID, j.deviceID)
	})
	return jf.NoContent()
}

// hlsAudioSegmentLegacy is GetHlsAudioSegmentLegacy: it served files from
// Jellyfin's transcode folder. The host keeps segments private, so these
// URLs (never produced by this server) answer 404.
func hlsAudioSegmentLegacy(c *jf.Ctx) (*wasmserver.Response, error) {
	f := strings.ToLower(c.Param("file"))
	if f != "stream.mp3" && f != "stream.aac" {
		return &wasmserver.Response{Status: http.StatusNotFound}, nil
	}
	return nil, jf.NotFound("Segment not found")
}

// hlsVideoLegacy is GetHlsPlaylistLegacy / GetHlsVideoSegmentLegacy (see above).
func hlsVideoLegacy(c *jf.Ctx) (*wasmserver.Response, error) {
	return nil, jf.NotFound("Playlist not found")
}
