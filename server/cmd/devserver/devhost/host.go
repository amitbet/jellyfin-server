// Package devhost emulates the DynApp agent's host API for native runs:
// SQLite (modernc.org/sqlite), blobs on disk, read-only media folders,
// ffprobe/ffmpeg media ops, image resizing in pure Go, outgoing HTTPS and
// WebSocket sends. It backs cmd/devserver and native tests; it is never
// part of the Wasm build.
package devhost

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "image/gif"

	"github.com/gorilla/websocket"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	_ "modernc.org/sqlite"
)

// Host is one emulated agent install.
type Host struct {
	DB      *sql.DB
	DataDir string
	Roots   []string // media roots (absolute, cleaned)
	Config  map[string]any
	FFmpeg  string
	FFprobe string
	Verbose bool
	wsMu    sync.Mutex
	conns   map[string]*WSConn
}

// WSConn is an open WebSocket.
type WSConn struct {
	Conn *websocket.Conn
	mu   sync.Mutex
}

// Send writes a text frame.
func (c *WSConn) Send(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Conn.WriteMessage(websocket.TextMessage, []byte(text))
}

// New opens (or creates) the SQLite database under dataDir. dbPath ""
// uses an in-memory database.
func New(dataDir string, roots []string) (*Host, error) {
	dsn := "file::memory:?_pragma=foreign_keys(0)"
	if dataDir != "" {
		if err := os.MkdirAll(filepath.Join(dataDir, "blobs"), 0o755); err != nil {
			return nil, err
		}
		dsn = "file:" + filepath.Join(dataDir, "db.sqlite") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // BEGIN/COMMIT arrive as separate calls
	h := &Host{DB: db, DataDir: dataDir, Config: map[string]any{}, conns: map[string]*WSConn{}, FFmpeg: "ffmpeg", FFprobe: "ffprobe"}
	for _, r := range roots {
		if r == "" {
			continue
		}
		abs, err := filepath.Abs(r)
		if err != nil {
			return nil, err
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		h.Roots = append(h.Roots, abs)
	}
	h.Config["mediaFolders"] = h.Roots
	return h, nil
}

type hostErr struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *hostErr) Error() string { return e.Code + ": " + e.Message }

func herr(code, msg string) error { return &hostErr{code, msg} }

// Call implements wasmserver.TestHost.
func (h *Host) Call(op string, args []byte) []byte {
	res, err := h.call(op, args)
	if err != nil {
		var he *hostErr
		if !errors.As(err, &he) {
			he = &hostErr{"Internal", err.Error()}
		}
		if h.Verbose {
			log.Printf("host %s error: %v", op, he)
		}
		b, _ := json.Marshal(map[string]any{"error": he})
		return b
	}
	b, err := json.Marshal(map[string]any{"result": res})
	if err != nil {
		b, _ = json.Marshal(map[string]any{"error": hostErr{"Internal", err.Error()}})
	}
	return b
}

func (h *Host) call(op string, raw []byte) (any, error) {
	var a map[string]any
	_ = json.Unmarshal(raw, &a)
	str := func(k string) string { s, _ := a[k].(string); return s }
	num := func(k string) float64 { f, _ := a[k].(float64); return f }
	switch op {
	case "db.exec":
		return h.dbExec(str("sql"), params(a["params"]))
	case "db.query":
		return h.dbQuery(str("sql"), params(a["params"]))
	case "log":
		log.Printf("[%s] %s", str("level"), str("message"))
		return nil, nil
	case "uuid":
		var b [16]byte
		_, _ = rand.Read(b[:])
		b[6] = b[6]&0x0f | 0x40
		b[8] = b[8]&0x3f | 0x80
		return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
	case "randomBase64":
		b := make([]byte, int(num("n")))
		_, _ = rand.Read(b)
		return base64.StdEncoding.EncodeToString(b), nil
	case "config.get":
		return h.Config, nil
	case "crypto.sha256":
		d, _ := base64.StdEncoding.DecodeString(str("data"))
		s := sha256.Sum256(d)
		return base64.StdEncoding.EncodeToString(s[:]), nil
	case "crypto.pbkdf2":
		salt, _ := base64.StdEncoding.DecodeString(str("salt"))
		prf := sha256.New
		if strings.EqualFold(strings.ReplaceAll(str("hash"), "-", ""), "SHA512") {
			prf = sha512.New
		}
		k, err := pbkdf2.Key(prf, str("password"), salt, int(num("iterations")), int(num("length")))
		return base64.StdEncoding.EncodeToString(k), err
	case "blobs.put":
		d, err := base64.StdEncoding.DecodeString(str("base64"))
		if err != nil {
			return nil, herr("InvalidArgument", "bad base64")
		}
		p, err := h.blobPath(str("key"))
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, d, 0o644); err != nil {
			return nil, err
		}
		_ = os.WriteFile(p+".mime", []byte(str("mime")), 0o644)
		return map[string]any{"key": str("key"), "size": len(d)}, nil
	case "blobs.get":
		p, err := h.blobPath(str("key"))
		if err != nil {
			return nil, err
		}
		d, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			return nil, nil
		}
		mime, _ := os.ReadFile(p + ".mime")
		return map[string]any{"base64": base64.StdEncoding.EncodeToString(d), "mime": string(mime), "size": len(d)}, err
	case "blobs.delete":
		p, err := h.blobPath(str("key"))
		if err != nil {
			return nil, err
		}
		_ = os.Remove(p)
		_ = os.Remove(p + ".mime")
		return nil, nil
	case "blobs.usage":
		var total int64
		if h.DataDir != "" {
			_ = filepath.Walk(filepath.Join(h.DataDir, "blobs"), func(_ string, fi os.FileInfo, err error) error {
				if err == nil && !fi.IsDir() {
					total += fi.Size()
				}
				return nil
			})
		}
		return map[string]any{"bytes": total, "quotaBytes": int64(16) << 30}, nil
	case "blobs.read":
		p, err := h.blobPath(str("key"))
		if err != nil {
			return nil, err
		}
		return readRange(p, int64(num("offset")), int(num("length")))
	case "fs.roots":
		out := []map[string]string{}
		for _, r := range h.Roots {
			out = append(out, map[string]string{"path": r, "name": filepath.Base(r)})
		}
		return out, nil
	case "fs.list":
		p, err := h.checkPath(str("path"))
		if err != nil {
			return nil, err
		}
		ents, err := os.ReadDir(p)
		if err != nil {
			return nil, herr("NotFound", err.Error())
		}
		out := []map[string]any{}
		for _, e := range ents {
			full := filepath.Join(p, e.Name())
			fi, err := os.Stat(full)
			if err != nil {
				continue
			}
			out = append(out, fileInfo(full, fi))
			if len(out) >= 10000 {
				break
			}
		}
		return map[string]any{"entries": out}, nil
	case "fs.stat":
		p, err := h.checkPath(str("path"))
		if err != nil {
			return nil, err
		}
		fi, err := os.Stat(p)
		if err != nil {
			return nil, nil
		}
		return fileInfo(p, fi), nil
	case "fs.read":
		p, err := h.checkPath(str("path"))
		if err != nil {
			return nil, err
		}
		return readRange(p, int64(num("offset")), int(num("length")))
	case "media.probe":
		p, err := h.checkPath(str("path"))
		if err != nil {
			return nil, err
		}
		out, err := exec.Command(h.FFprobe, "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", "-show_chapters", p).Output()
		if err != nil {
			return nil, herr("Unavailable", "ffprobe: "+err.Error())
		}
		return json.RawMessage(out), nil
	case "media.extractImage":
		p, err := h.checkPath(str("path"))
		if err != nil {
			return nil, err
		}
		args := []string{"-v", "error"}
		stream := int(num("stream"))
		if _, ok := a["stream"]; !ok {
			stream = -1
		}
		if stream < 0 {
			args = append(args, "-ss", fmt.Sprintf("%.3f", num("atSeconds")))
		}
		args = append(args, "-i", p)
		if stream >= 0 {
			args = append(args, "-map", fmt.Sprintf("0:%d", stream))
		}
		vf := "scale='trunc(iw*sar/2)*2':'ih'"
		if w := int(num("maxWidth")); w > 0 {
			vf = fmt.Sprintf("scale='min(%d,iw)':-2", w)
		}
		args = append(args, "-frames:v", "1", "-vf", vf, "-f", "image2", "-c:v", "mjpeg", "-")
		out, err := exec.Command(h.FFmpeg, args...).Output()
		if err != nil || len(out) == 0 {
			return nil, herr("Unavailable", fmt.Sprint("ffmpeg extractImage failed: ", err))
		}
		return map[string]string{"base64": base64.StdEncoding.EncodeToString(out)}, nil
	case "media.extractSubtitle":
		p, err := h.checkPath(str("path"))
		if err != nil {
			return nil, err
		}
		format := map[string]string{"vtt": "webvtt", "srt": "srt", "ass": "ass"}[str("format")]
		if format == "" {
			return nil, herr("InvalidArgument", "format")
		}
		args := []string{"-v", "error", "-i", p}
		if s := int(num("stream")); s >= 0 {
			args = append(args, "-map", fmt.Sprintf("0:%d", s))
		}
		args = append(args, "-f", format, "-")
		out, err := exec.Command(h.FFmpeg, args...).Output()
		if err != nil {
			return nil, herr("Unavailable", "ffmpeg: "+err.Error())
		}
		return map[string]string{"base64": base64.StdEncoding.EncodeToString(out)}, nil
	case "media.stopTranscode":
		stopJob(str("jobId"))
		return nil, nil
	case "image.info", "image.resize":
		src, _ := a["source"].(map[string]any)
		data, err := h.imageSource(src)
		if err != nil {
			return nil, err
		}
		if op == "image.info" {
			cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				return nil, herr("InvalidArgument", err.Error())
			}
			return map[string]any{"width": cfg.Width, "height": cfg.Height, "mime": "image/" + format}, nil
		}
		return resize(data, int(num("maxWidth")), int(num("maxHeight")), int(num("quality")), str("format"))
	case "ws.send":
		h.wsMu.Lock()
		c := h.conns[str("connId")]
		h.wsMu.Unlock()
		if c == nil {
			return nil, herr("NotFound", "connection closed")
		}
		return nil, c.Send(str("text"))
	case "ws.close":
		h.wsMu.Lock()
		c := h.conns[str("connId")]
		h.wsMu.Unlock()
		if c != nil {
			_ = c.Conn.Close()
		}
		return nil, nil
	case "ws.list":
		h.wsMu.Lock()
		defer h.wsMu.Unlock()
		ids := []string{}
		for id := range h.conns {
			ids = append(ids, id)
		}
		return ids, nil
	case "net.request":
		return h.netRequest(raw)
	}
	return nil, herr("NotImplemented", "devhost: op "+op+" is not emulated")
}

// AddConn registers an open WebSocket; RemoveConn forgets it.
func (h *Host) AddConn(id string, c *WSConn) { h.wsMu.Lock(); h.conns[id] = c; h.wsMu.Unlock() }
func (h *Host) RemoveConn(id string)         { h.wsMu.Lock(); delete(h.conns, id); h.wsMu.Unlock() }

func params(v any) []any {
	arr, _ := v.([]any)
	out := make([]any, len(arr))
	for i, p := range arr {
		switch x := p.(type) {
		case float64:
			if x == float64(int64(x)) {
				out[i] = int64(x)
			} else {
				out[i] = x
			}
		case bool:
			if x {
				out[i] = int64(1)
			} else {
				out[i] = int64(0)
			}
		case map[string]any, []any:
			b, _ := json.Marshal(x)
			out[i] = string(b)
		default:
			out[i] = x
		}
	}
	return out
}

func (h *Host) dbExec(q string, args []any) (any, error) {
	res, err := h.DB.Exec(q, args...)
	if err != nil {
		return nil, herr("SqliteError", err.Error())
	}
	changes, _ := res.RowsAffected()
	last, _ := res.LastInsertId()
	return map[string]int64{"changes": changes, "lastInsertRowid": last}, nil
}

// MaxQueryRows is the agent's db.query row limit (shellagent/hosted
// hostapi.go maxQueryRows); a larger result is an error, as on the agent.
var MaxQueryRows = 10000

func (h *Host) dbQuery(q string, args []any) (any, error) {
	rows, err := h.DB.Query(q, args...)
	if err != nil {
		return nil, herr("SqliteError", err.Error())
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	out := []map[string]any{}
	for rows.Next() {
		if len(out) >= MaxQueryRows {
			return nil, herr("SQLiteError", fmt.Sprintf("query returned more than %d rows; add a LIMIT: %.200s", MaxQueryRows, q))
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, herr("SqliteError", err.Error())
		}
		row := map[string]any{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				row[c] = string(b)
			} else {
				row[c] = vals[i]
			}
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, herr("SqliteError", err.Error())
	}
	return out, nil
}

func (h *Host) blobPath(key string) (string, error) {
	if key == "" || len(key) > 128 || strings.ContainsAny(key, `/\`) || strings.Trim(key, "A-Za-z0-9._-") == "" && false {
		return "", herr("InvalidArgument", "bad blob key")
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return "", herr("InvalidArgument", "bad blob key")
		}
	}
	if h.DataDir == "" {
		dir := filepath.Join(os.TempDir(), "devhost-blobs")
		_ = os.MkdirAll(dir, 0o755)
		return filepath.Join(dir, key), nil
	}
	return filepath.Join(h.DataDir, "blobs", key), nil
}

// BlobFile returns the on-disk path of a blob (for host-streamed bodies).
func (h *Host) BlobFile(key string) (string, error) { return h.blobPath(key) }

// CheckPath cleans p, resolves symlinks and requires it under a root.
func (h *Host) CheckPath(p string) (string, error) { return h.checkPath(p) }

func (h *Host) checkPath(p string) (string, error) {
	if p == "" || !filepath.IsAbs(p) {
		return "", herr("PermissionDenied", "path must be absolute")
	}
	p = filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	for _, r := range h.Roots {
		if p == r || strings.HasPrefix(p, r+string(filepath.Separator)) {
			return p, nil
		}
	}
	return "", herr("PermissionDenied", "path is outside the media folders: "+p)
}

func fileInfo(p string, fi os.FileInfo) map[string]any {
	return map[string]any{"name": fi.Name(), "path": p, "isDir": fi.IsDir(), "size": fi.Size(),
		"mtimeMs": fi.ModTime().UnixMilli(), "ctimeMs": fi.ModTime().UnixMilli()}
}

func readRange(p string, off int64, n int) (any, error) {
	if n <= 0 || n > 1<<20 {
		n = 1 << 20
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, herr("NotFound", err.Error())
	}
	defer f.Close()
	fi, _ := f.Stat()
	buf := make([]byte, n)
	read, err := f.ReadAt(buf, off)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return map[string]any{"size": fi.Size(), "base64": base64.StdEncoding.EncodeToString(buf[:read])}, nil
}

func (h *Host) imageSource(src map[string]any) ([]byte, error) {
	if p, _ := src["path"].(string); p != "" {
		cp, err := h.checkPath(p)
		if err != nil {
			return nil, err
		}
		return os.ReadFile(cp)
	}
	if k, _ := src["blob"].(string); k != "" {
		p, err := h.blobPath(k)
		if err != nil {
			return nil, err
		}
		d, err := os.ReadFile(p)
		if err != nil {
			return nil, herr("NotFound", "blob not found")
		}
		return d, nil
	}
	if b, _ := src["base64"].(string); b != "" {
		return base64.StdEncoding.DecodeString(b)
	}
	return nil, herr("InvalidArgument", "image source required")
}

func resize(data []byte, maxW, maxH, quality int, format string) (any, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, herr("InvalidArgument", "decode: "+err.Error())
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := 1.0
	if maxW > 0 && w > maxW {
		scale = float64(maxW) / float64(w)
	}
	if maxH > 0 && float64(h)*scale > float64(maxH) {
		scale = float64(maxH) / float64(h)
	}
	nw, nh := max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	var out bytes.Buffer
	mime := "image/jpeg"
	if format == "png" {
		mime = "image/png"
		err = png.Encode(&out, dst)
	} else {
		if quality <= 0 || quality > 100 {
			quality = 90
		}
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality})
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"base64": base64.StdEncoding.EncodeToString(out.Bytes()), "width": nw, "height": nh, "mime": mime}, nil
}

func (h *Host) netRequest(raw []byte) (any, error) {
	var r struct {
		URL        string            `json:"url"`
		Method     string            `json:"method"`
		Headers    map[string]string `json:"headers"`
		Body       *string           `json:"body"`
		BodyBase64 *string           `json:"bodyBase64"`
		TimeoutMs  int               `json:"timeoutMs"`
	}
	_ = json.Unmarshal(raw, &r)
	if !strings.HasPrefix(r.URL, "https://") {
		return nil, herr("PermissionDenied", "only https is allowed")
	}
	var body io.Reader
	if r.Body != nil {
		body = strings.NewReader(*r.Body)
	} else if r.BodyBase64 != nil {
		d, _ := base64.StdEncoding.DecodeString(*r.BodyBase64)
		body = bytes.NewReader(d)
	}
	if r.Method == "" {
		r.Method = "GET"
	}
	req, err := http.NewRequest(r.Method, r.URL, body)
	if err != nil {
		return nil, err
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	to := 30 * time.Second
	if r.TimeoutMs > 0 {
		to = time.Duration(r.TimeoutMs) * time.Millisecond
	}
	resp, err := (&http.Client{Timeout: to}).Do(req)
	if err != nil {
		return nil, herr("NetworkError", err.Error())
	}
	defer resp.Body.Close()
	d, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	headers := map[string]string{}
	for k := range resp.Header {
		headers[strings.ToLower(k)] = resp.Header.Get(k)
	}
	b64 := base64.StdEncoding.EncodeToString(d)
	return map[string]any{"status": resp.StatusCode, "headers": headers, "bodyBase64": b64}, nil
}
