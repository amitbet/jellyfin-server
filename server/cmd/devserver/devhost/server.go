package devhost

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/gorilla/websocket"
)

// Server serves a registered wasmserver.Server over HTTP the way the
// agent's public listener (server.http) does.
type Server struct {
	Host       *Host
	WebDir     string   // served at /web/ like server.assets web.zip
	WebArchive string   // archive name the guest uses in {asset:{archive}}
	WSPaths    []string // server.http.websocket
	StoreID    string
	// Rewrite, when set, may change the request and the call context
	// before the guest sees them (tests use it to emulate LAN or remote
	// peers and the DynApp-authenticated loopback port: ctx "public":false
	// and a "user").
	Rewrite  func(r *http.Request, req *wasmserver.Request, ctx map[string]any)
	mu       sync.Mutex // calls are serialized like the agent's runtime
	upgrader websocket.Upgrader
	jobWake  chan struct{}
}

// Dispatch runs one call against the guest, serialized.
func (s *Server) Dispatch(kind string, input any) (json.RawMessage, error) {
	s.mu.Lock()
	reply := wasmserver.Dispatch(kind, input)
	s.mu.Unlock()
	var env struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
			Code    string `json:"code"`
			Stack   string `json:"stack"`
		} `json:"error"`
	}
	if err := json.Unmarshal(reply, &env); err != nil {
		return nil, err
	}
	if !env.OK {
		if env.Error.Stack != "" {
			log.Printf("guest %s error: %s\n%s", kind, env.Error.Message, env.Error.Stack)
		}
		return nil, fmt.Errorf("%s: %s", env.Error.Code, env.Error.Message)
	}
	return env.Result, nil
}

// Start runs onInstall/onStart and the onJob loop.
func (s *Server) Start() error {
	if s.StoreID == "" {
		s.StoreID = "amit-bet/jellyfin-server"
	}
	s.upgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	ctx := map[string]any{"storeId": s.StoreID, "now": time.Now().UnixMilli()}
	if _, err := s.Dispatch("hook", map[string]any{"name": "onStart", "ctx": ctx}); err != nil {
		return err
	}
	s.jobWake = make(chan struct{}, 1)
	go s.jobLoop()
	return nil
}

// WakeJobs runs onJob soon (tests use it instead of waiting).
func (s *Server) WakeJobs() {
	select {
	case s.jobWake <- struct{}{}:
	default:
	}
}

func (s *Server) jobLoop() {
	for {
		res, err := s.Dispatch("hook", map[string]any{"name": "onJob", "ctx": map[string]any{"storeId": s.StoreID, "now": time.Now().UnixMilli()}})
		wait := time.Minute
		if err != nil {
			log.Printf("onJob: %v", err)
		} else {
			var r struct {
				AfterMs int64 `json:"afterMs"`
			}
			_ = json.Unmarshal(res, &r)
			if r.AfterMs > 0 {
				wait = time.Duration(max(r.AfterMs, 100)) * time.Millisecond
			} else {
				wait = 24 * time.Hour
			}
		}
		select {
		case <-time.After(wait):
		case <-s.jobWake:
		}
	}
}

func (s *Server) isWS(p string) bool {
	for _, w := range s.WSPaths {
		if strings.HasSuffix(w, "/*") && strings.HasPrefix(p, strings.TrimSuffix(w, "*")) || strings.EqualFold(p, w) {
			return true
		}
	}
	return false
}

func toRequest(r *http.Request) (*wasmserver.Request, error) {
	q := map[string]string{}
	qa := map[string][]string{}
	for k, vs := range r.URL.Query() {
		q[k] = vs[0]
		qa[k] = vs
	}
	h := map[string]string{}
	for k := range r.Header {
		h[strings.ToLower(k)] = strings.Join(r.Header.Values(k), ", ")
	}
	req := &wasmserver.Request{Method: r.Method, Path: r.URL.Path, Query: q, QueryAll: qa, Headers: h,
		RemoteAddr: r.RemoteAddr, Scheme: "http", Host: r.Host}
	if r.TLS != nil {
		req.Scheme = "https"
	}
	if r.Body != nil {
		data, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		if err != nil {
			return nil, err
		}
		if len(data) > 0 {
			ct := strings.ToLower(r.Header.Get("Content-Type"))
			if isTextual(ct) && json.Valid(data) || strings.HasPrefix(ct, "text/") || strings.Contains(ct, "x-www-form-urlencoded") {
				s := string(data)
				req.Body = &s
			} else {
				b := base64.StdEncoding.EncodeToString(data)
				req.BodyBase64 = &b
			}
		}
	}
	return req, nil
}

func isTextual(ct string) bool { return ct == "" || strings.Contains(ct, "json") }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() {
		if s.Host.Verbose {
			log.Printf("%s %s %v", r.Method, r.URL.RequestURI(), time.Since(start).Round(time.Millisecond))
		}
	}()
	if s.isWS(r.URL.Path) && websocket.IsWebSocketUpgrade(r) {
		s.serveWS(w, r)
		return
	}
	if s.WebDir != "" && (r.Method == "GET" || r.Method == "HEAD") && strings.HasPrefix(r.URL.Path, "/web/") {
		rel := strings.TrimPrefix(path.Clean(r.URL.Path), "/web")
		if rel == "/" || rel == "" {
			rel = "/index.html"
		}
		full := filepath.Join(s.WebDir, filepath.FromSlash(rel))
		if fi, err := os.Stat(full); err == nil && !fi.IsDir() {
			http.ServeFile(w, r, full)
			return
		}
	}
	req, err := toRequest(r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx := map[string]any{"user": nil, "public": true, "requestId": fmt.Sprint(time.Now().UnixNano())}
	if s.Rewrite != nil {
		s.Rewrite(r, req, ctx)
	}
	res, err := s.Dispatch("handle", map[string]any{"req": req, "ctx": ctx})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	var resp wasmserver.Response
	if err := json.Unmarshal(res, &resp); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	s.writeResponse(w, r, &resp)
}

func (s *Server) writeResponse(w http.ResponseWriter, r *http.Request, resp *wasmserver.Response) {
	for k, v := range resp.Headers {
		w.Header().Set(k, v)
	}
	status := resp.Status
	if status == 0 {
		status = 200
	}
	switch {
	case resp.File != nil:
		p, err := s.Host.CheckPath(resp.File.Path)
		if err != nil {
			http.Error(w, err.Error(), 403)
			return
		}
		serveFile(w, r, p, resp.File.ContentType, resp.File.Download)
	case resp.Blob != nil:
		p, err := s.Host.BlobFile(resp.Blob.Key)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		ct := resp.Blob.ContentType
		if ct == "" {
			if m, err := os.ReadFile(p + ".mime"); err == nil {
				ct = string(m)
			}
		}
		serveFile(w, r, p, ct, "")
	case resp.Asset != nil:
		if s.WebDir == "" || (s.WebArchive != "" && resp.Asset.Archive != s.WebArchive) {
			http.NotFound(w, r)
			return
		}
		full := filepath.Join(s.WebDir, filepath.FromSlash(path.Clean("/"+resp.Asset.Path)))
		if fi, err := os.Stat(full); err != nil || fi.IsDir() {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, full)
	case resp.Transcode != nil:
		s.serveTranscode(w, r, resp.Transcode)
	case resp.JSON != nil:
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(resp.JSON)
	case resp.BodyBase64 != nil:
		d, _ := base64.StdEncoding.DecodeString(*resp.BodyBase64)
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/octet-stream")
		}
		w.WriteHeader(status)
		if r.Method != "HEAD" {
			_, _ = w.Write(d)
		}
	case resp.Body != nil:
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		}
		w.WriteHeader(status)
		if r.Method != "HEAD" {
			_, _ = io.WriteString(w, *resp.Body)
		}
	default:
		w.WriteHeader(status)
	}
}

func serveFile(w http.ResponseWriter, r *http.Request, p, ct, download string) {
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	if ct == "" {
		ct = mime.TypeByExtension(filepath.Ext(p))
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if download != "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": download}))
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, fi.Size(), fi.ModTime().UnixNano()))
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

var connSeq struct {
	sync.Mutex
	n int
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	req, err := toRequest(r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	connSeq.Lock()
	connSeq.n++
	id := fmt.Sprintf("c%d-%d", time.Now().UnixNano(), connSeq.n)
	connSeq.Unlock()
	wctx := map[string]any{"user": nil, "public": true, "requestId": id}
	if s.Rewrite != nil {
		s.Rewrite(r, req, wctx)
	}
	res, err := s.Dispatch("ws", map[string]any{"event": "open", "connId": id, "req": req, "ctx": wctx})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	var reply wasmserver.WSReply
	_ = json.Unmarshal(res, &reply)
	if !reply.Accept {
		http.Error(w, "Forbidden", 403)
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	wc := &WSConn{Conn: conn}
	s.Host.AddConn(id, wc)
	defer func() {
		s.Host.RemoveConn(id)
		_ = conn.Close()
		_, _ = s.Dispatch("ws", map[string]any{"event": "close", "connId": id})
	}()
	for _, t := range reply.Send {
		_ = wc.Send(t)
	}
	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if mt != websocket.TextMessage {
			continue
		}
		res, err := s.Dispatch("ws", map[string]any{"event": "message", "connId": id, "text": string(data)})
		if err != nil {
			continue
		}
		var rep wasmserver.WSReply
		_ = json.Unmarshal(res, &rep)
		for _, t := range rep.Send {
			_ = wc.Send(t)
		}
	}
}

// ListenAndServe serves on addr.
func (s *Server) ListenAndServe(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return http.Serve(ln, s)
}
