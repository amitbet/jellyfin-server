// Port of Jellyfin.Api/Controllers/VideosController.cs (GetVideoStream,
// GetVideoStreamByContainer), Jellyfin.Api/Controllers/AudioController.cs,
// Jellyfin.Api/Helpers/AudioHelper.cs and FileStreamResponseHelpers.cs.
//
// Static (direct) streams become Response.File (the host answers Range,
// HEAD and If-Modified-Since); everything else becomes a progressive
// Response.Transcode.
package media

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	// "{itemId}/stream" and "{itemId}/stream.{container}" share one
	// segment pattern (the router matches whole segments); literal routes
	// such as master.m3u8 or AdditionalParts win over it.
	jf.Route("GET", "/Videos/{itemId}/{file}", jf.Anonymous, videoStreamRoute)
	jf.Route("GET", "/Audio/{itemId}/{file}", jf.Anonymous, audioStreamRoute)
}

// splitStreamFile accepts "stream" or "stream.{container}".
func splitStreamFile(f string) (container string, ok bool) {
	lf := strings.ToLower(f)
	if lf == "stream" {
		return "", true
	}
	if strings.HasPrefix(lf, "stream.") && len(f) > len("stream.") {
		return f[len("stream."):], true
	}
	return "", false
}

func videoStreamRoute(c *jf.Ctx) (*wasmserver.Response, error) {
	container, ok := splitStreamFile(c.Param("file"))
	if !ok {
		return nil, jf.NotFound("Not found")
	}
	return serveStream(c, true, container)
}

func audioStreamRoute(c *jf.Ctx) (*wasmserver.Response, error) {
	container, ok := splitStreamFile(c.Param("file"))
	if !ok {
		return nil, jf.NotFound("Not found")
	}
	return serveStream(c, false, container)
}

// serveStream is VideosController.GetVideoStream / AudioHelper.GetAudioStream.
func serveStream(c *jf.Ctx, isVideo bool, container string) (*wasmserver.Response, error) {
	r, err := parseStreamRequest(c, isVideo, container)
	if err != nil {
		return nil, err
	}
	st, err := buildStreamState(c, r, false)
	if err != nil {
		return nil, err
	}
	if r.Static && st.InputProtocol == model.ProtocolHttp {
		// GetStaticRemoteStreamResult proxies the remote file; the guest
		// cannot stream bodies, so send the client to the source.
		return jf.Redirect(st.MediaPath), nil
	}
	if r.Static && st.InputProtocol != model.ProtocolFile {
		return nil, jf.BadRequest("Input protocol " + string(st.InputProtocol) + " cannot be streamed statically")
	}
	isDisc := st.MediaSource.VideoType != nil && (*st.MediaSource.VideoType == model.VideoTypeBluRay || *st.MediaSource.VideoType == model.VideoTypeDvd)
	if r.Static && (!isVideo || !isDisc) {
		ct := mimeOrEmpty("." + st.OutputContainer)
		if ct == "" {
			ct = MimeType(st.MediaPath)
		}
		return &wasmserver.Response{Status: http.StatusOK, File: &wasmserver.FileBody{Path: st.MediaPath, ContentType: ct}}, nil
	}
	return progressiveTranscode(c, st)
}

func mimeOrEmpty(ext string) string {
	if m, ok := mimeTypes[strings.ToLower(ext)]; ok {
		return m
	}
	return ""
}

// progressiveTranscode is FileStreamResponseHelpers.GetTranscodedFile.
func progressiveTranscode(c *jf.Ctx, st *streamState) (*wasmserver.Response, error) {
	if st.InputProtocol != model.ProtocolFile {
		return nil, jf.BadRequest("Only local files can be transcoded")
	}
	if recentlyStopped(st.Req.PlaySessionID) {
		return nil, jf.NotFound("Playback stopped")
	}
	body := st.transcodeBody("", "progressive")
	jobID := st.Req.PlaySessionID
	if jobID == "" {
		jobID = newPlaySessionID()
	}
	body.JobID = jobID + "_" + paramsHash(body)
	deviceID := st.Req.DeviceID
	if deviceID == "" {
		deviceID = deviceIDOf(c)
	}
	registerJob(&transcodeJob{id: body.JobID, playSessionID: st.Req.PlaySessionID, deviceID: deviceID, itemID: jf.FormatID(st.Req.ItemID), kind: "Progressive", source: st.MediaSource})
	reportTranscoding(deviceID, st, body)
	ct := MimeType("." + body.Container)
	if c.Req.Method == "HEAD" {
		return &wasmserver.Response{Status: http.StatusOK, Headers: map[string]string{"Content-Type": ct, "Accept-Ranges": "none"}}, nil
	}
	return &wasmserver.Response{Status: http.StatusOK, Transcode: body,
		Headers: map[string]string{"Content-Type": ct, "Accept-Ranges": "none"}}, nil
}

// transcodingInfo is MediaBrowser.Model/Session/TranscodingInfo.cs.
type transcodingInfo struct {
	AudioCodec               string                `json:"AudioCodec,omitempty"`
	VideoCodec               string                `json:"VideoCodec,omitempty"`
	Container                string                `json:"Container,omitempty"`
	IsVideoDirect            bool                  `json:"IsVideoDirect"`
	IsAudioDirect            bool                  `json:"IsAudioDirect"`
	Bitrate                  *int                  `json:"Bitrate,omitempty"`
	Framerate                *float32              `json:"Framerate,omitempty"`
	CompletionPercentage     *float64              `json:"CompletionPercentage,omitempty"`
	Width                    *int                  `json:"Width,omitempty"`
	Height                   *int                  `json:"Height,omitempty"`
	AudioChannels            *int                  `json:"AudioChannels,omitempty"`
	HardwareAccelerationType string                `json:"HardwareAccelerationType,omitempty"`
	TranscodeReasons         model.TranscodeReason `json:"TranscodeReasons"`
}

// reportTranscoding is TranscodeManager.ReportTranscodingProgress's
// session update (static values: the host does not report progress).
var reportTranscoding = func(deviceID string, st *streamState, b *wasmserver.TranscodeBody) {
	w, h := st.outputSize()
	wasmserver.Log("info", "Playback encoder", b.Output, "video", b.VideoCodec, "audio", b.AudioCodec,
		"width", deref(w), "height", deref(h), "video bitrate", b.VideoBitrate)
	if deviceID == "" {
		return
	}
	info := transcodingInfo{
		AudioCodec: st.ActualOutputAudioCodec(), VideoCodec: st.ActualOutputVideoCodec(), Container: b.Container,
		IsVideoDirect: isCopy(st.OutputVideoCodec), IsAudioDirect: isCopy(st.OutputAudioCodec),
		Width: w, Height: h, AudioChannels: st.OutputAudioChannels, Framerate: st.TargetFramerate(),
		TranscodeReasons: model.ParseTranscodeReasons(strings.Split(st.Req.TranscodeReasons, ",")),
	}
	total := deref(st.OutputAudioBitrate) + deref(st.OutputVideoBitrate)
	if total > 0 {
		info.Bitrate = &total
	}
	if data, err := jsonMarshal(info); err == nil {
		_ = jf.ReportTranscodingInfo(deviceID, data)
	}
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }
