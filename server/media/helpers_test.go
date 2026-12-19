package media

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

// fakeHost answers host ops for native tests (wasmserver.TestHost).
type fakeHost struct {
	blobs     map[string][]byte
	files     map[string][]byte
	calls     []string
	resizes   []map[string]any
	stopped   []string
	extracted map[string]string // "path|stream|format" -> data
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{blobs: map[string][]byte{}, files: map[string][]byte{}, extracted: map[string]string{}}
	wasmserver.TestHost = h.handle
	t.Cleanup(func() { wasmserver.TestHost = nil })
	return h
}

func ok(v any) []byte {
	data, _ := json.Marshal(map[string]any{"result": v})
	return data
}

func fail(code, msg string) []byte {
	data, _ := json.Marshal(map[string]any{"error": map[string]string{"code": code, "message": msg}})
	return data
}

func solidPNG(w, h int, c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// validBlobKey is the agent's blobKeyPattern (shellagent/hosted/hostapi.go).
var validBlobKey = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

func (h *fakeHost) handle(op string, args []byte) []byte {
	h.calls = append(h.calls, op)
	var a map[string]any
	_ = json.Unmarshal(args, &a)
	str := func(k string) string { s, _ := a[k].(string); return s }
	switch op {
	case "db.query":
		return ok([]any{})
	case "db.exec":
		return ok(map[string]any{"changes": 0})
	case "blobs.put":
		if !validBlobKey.MatchString(str("key")) {
			return fail("InvalidArgument", "blob keys must match [A-Za-z0-9._-]{1,128}")
		}
		data, _ := base64.StdEncoding.DecodeString(str("base64"))
		h.blobs[str("key")] = data
		return ok(map[string]any{"key": str("key"), "size": len(data)})
	case "blobs.get":
		d, found := h.blobs[str("key")]
		if !found {
			return ok(nil)
		}
		return ok(map[string]any{"base64": base64.StdEncoding.EncodeToString(d), "mime": "", "size": len(d)})
	case "blobs.read":
		d, found := h.blobs[str("key")]
		if !found {
			return fail("NotFound", "no blob")
		}
		n := len(d)
		if n > 1 {
			n = 1
		}
		return ok(map[string]any{"base64": base64.StdEncoding.EncodeToString(d[:n]), "Size": len(d)})
	case "blobs.delete":
		delete(h.blobs, str("key"))
		return ok(nil)
	case "fs.stat":
		if d, found := h.files[str("path")]; found {
			return ok(map[string]any{"name": str("path"), "path": str("path"), "size": len(d), "mtimeMs": 1000})
		}
		return ok(nil)
	case "fs.read":
		d, found := h.files[str("path")]
		if !found {
			return fail("NotFound", "no file")
		}
		return ok(map[string]any{"size": len(d), "base64": base64.StdEncoding.EncodeToString(d)})
	case "image.info":
		return ok(map[string]any{"width": 1000, "height": 1500, "mime": "image/jpeg"})
	case "image.resize":
		h.resizes = append(h.resizes, a)
		w, _ := a["maxWidth"].(float64)
		hh, _ := a["maxHeight"].(float64)
		if w == 0 {
			w = 32
		}
		if hh == 0 {
			hh = 32
		}
		data := solidPNG(int(w), int(hh), color.RGBA{200, 10, 10, 255})
		return ok(map[string]any{"base64": base64.StdEncoding.EncodeToString(data), "width": int(w), "height": int(hh), "mime": "image/png"})
	case "media.extractSubtitle":
		key := str("path") + "|" + jsonNum(a["stream"]) + "|" + str("format")
		if d, found := h.extracted[key]; found {
			return ok(map[string]any{"base64": base64.StdEncoding.EncodeToString([]byte(d))})
		}
		return fail("NotFound", "no subtitle "+key)
	case "media.stopTranscode":
		h.stopped = append(h.stopped, str("jobId"))
		return ok(nil)
	case "net.request":
		data := solidPNG(4, 4, color.White)
		return ok(map[string]any{"status": 200, "headers": map[string]string{"Content-Type": "image/png"}, "bodyBase64": base64.StdEncoding.EncodeToString(data)})
	}
	return fail("NoHost", "unhandled op "+op)
}

func jsonNum(v any) string {
	f, _ := v.(float64)
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// fakeLibrary installs store stubs.
type fakeLibrary struct {
	items   map[string]*library.Item
	streams map[string][]model.MediaStream
	saved   map[string][]model.MediaStream
}

func newFakeLibrary(t *testing.T) *fakeLibrary {
	l := &fakeLibrary{items: map[string]*library.Item{}, streams: map[string][]model.MediaStream{}, saved: map[string][]model.MediaStream{}}
	oldItem, oldStreams, oldAtt, oldPath, oldUser, oldSel, oldSeg, oldSave, oldSaveImg := getItem, getStreams, getAttachments, findByPath, getUser, userStreamSelection, hasSegments, saveStreams, saveItemImages
	getItem = func(id string) (*library.Item, error) { return l.items[id], nil }
	oldImageItem := getImageItem
	getImageItem = getItem
	t.Cleanup(func() { getImageItem = oldImageItem })
	getStreams = func(id string) ([]model.MediaStream, error) {
		return append([]model.MediaStream{}, l.streams[id]...), nil
	}
	getAttachments = func(string) ([]model.MediaAttachment, error) { return nil, nil }
	findByPath = func(string, *bool) (*library.Item, error) { return nil, nil }
	getUser = func(string) (*jf.User, error) { return nil, nil }
	userStreamSelection = func(string, *library.Item) (*int, *int) { return nil, nil }
	hasSegments = func(string) bool { return false }
	saveStreams = func(id string, s []model.MediaStream) error { l.saved[id] = s; l.streams[id] = s; return nil }
	saveItemImages = func(id string, imgs []library.ImageInfo) error { l.items[id].Images = imgs; return nil }
	oldReport := reportTranscoding
	reportTranscoding = func(string, *streamState, *wasmserver.TranscodeBody) {}
	oldStore := storeBlurHash
	storeBlurHash = func(string, string, string, int, int) {}
	jobs = map[string]*transcodeJob{}
	clear(stoppedSessions)
	t.Cleanup(func() {
		getItem, getStreams, getAttachments, findByPath, getUser, userStreamSelection, hasSegments, saveStreams, saveItemImages = oldItem, oldStreams, oldAtt, oldPath, oldUser, oldSel, oldSeg, oldSave, oldSaveImg
		reportTranscoding = oldReport
		storeBlurHash = oldStore
	})
	return l
}

func ip32(v int) *int        { return &v }
func f32(v float32) *float32 { return &v }
func f64(v float64) *float64 { return &v }

const movieID = "11d229b72d484b959f9b49f6ab75e613"

// addMovie adds an mp4 h264/ac3/aac movie with an external srt.
func (l *fakeLibrary) addMovie(path string, streams []model.MediaStream) *library.Item {
	mod := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	rt := int64(25801230336)
	it := &library.Item{ID: movieID, Kind: "Movie", MediaType: "Video", Name: "My Movie", Path: path, RunTimeTicks: &rt, DateModified: &mod}
	l.items[it.ID] = it
	l.streams[it.ID] = streams
	return it
}

func h264aacStreams() []model.MediaStream {
	return []model.MediaStream{
		{Type: model.StreamVideo, Index: 0, Codec: "h264", CodecTag: "avc1", Profile: "High", Level: f64(41), Width: ip32(1280), Height: ip32(720),
			BitDepth: ip32(8), BitRate: ip32(2032876), AverageFrameRate: f32(23.976), RealFrameRate: f32(23.976), IsDefault: true, PixelFormat: "yuv420p", IsAVC: model.BoolPtr(true), RefFrames: ip32(1)},
		{Type: model.StreamAudio, Index: 1, Codec: "ac3", Language: "eng", ChannelLayout: "5.1", Channels: ip32(6), SampleRate: ip32(48000), BitRate: ip32(384000), IsDefault: true},
		{Type: model.StreamAudio, Index: 2, Codec: "aac", Language: "eng", ChannelLayout: "stereo", Channels: ip32(2), SampleRate: ip32(48000), BitRate: ip32(164741), Profile: "LC"},
		{Type: model.StreamSubtitle, Index: 3, Codec: "srt", Language: "eng", IsExternal: true, Path: "/media/movie.eng.srt"},
	}
}

// ctx builds a request context (API-key admin caller from localhost).
func ctx(method, rawURL string, params map[string]string) *jf.Ctx {
	u, _ := url.Parse(rawURL)
	q := map[string]string{}
	qa := map[string][]string{}
	for k, v := range u.Query() {
		q[k] = v[0]
		qa[k] = v
	}
	p := map[string]string{}
	for k, v := range params {
		p[strings.ToLower(k)] = v
	}
	return &jf.Ctx{
		Req:    &wasmserver.Request{Method: method, Path: u.Path, Query: q, QueryAll: qa, Headers: map[string]string{}, RemoteAddr: "127.0.0.1:5000"},
		Params: p, Path: u.Path,
		Auth: &jf.AuthInfo{IsAPIKey: true, IsAdmin: true, Token: "TOKEN", DeviceID: "dev1"},
	}
}

func withBody(c *jf.Ctx, body string) *jf.Ctx {
	c.Req.Body = &body
	return c
}

func decode(t *testing.T, r *wasmserver.Response, v any) {
	t.Helper()
	if r == nil || r.Body == nil {
		t.Fatalf("no JSON body: %+v", r)
	}
	if err := json.Unmarshal([]byte(*r.Body), v); err != nil {
		t.Fatalf("decode: %v\n%s", err, *r.Body)
	}
}

func mustOK(t *testing.T) func(*wasmserver.Response, error) *wasmserver.Response {
	return func(r *wasmserver.Response, err error) *wasmserver.Response { return mustOK2(t, r, err) }
}

func mustOK2(t *testing.T, r *wasmserver.Response, err error) *wasmserver.Response {
	t.Helper()
	if err != nil {
		t.Fatalf("handler error: %v", err)
	}
	if r == nil {
		t.Fatal("nil response")
	}
	return r
}
