// Command devserver runs the Jellyfin port natively on :8096 with an
// emulated DynApp agent (see devhost): real SQLite, read-only media roots,
// ffprobe/ffmpeg, image resizing, WebSockets and the jellyfin-web UI.
//
//	go run ./cmd/devserver -media ~/Movies -web /tmp/dynapp-jellyfin-portable-10.11.11/jellyfin/jellyfin-web
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/app"
	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
)

func main() {
	addr := flag.String("addr", ":8096", "listen address")
	media := flag.String("media", "", "comma-separated media folders (read-only roots)")
	web := flag.String("web", "", "jellyfin-web directory served at /web/")
	data := flag.String("data", filepath.Join(os.TempDir(), "jellyfin-devserver"), "data directory (SQLite, blobs)")
	ffmpeg := flag.String("ffmpeg", "ffmpeg", "ffmpeg binary")
	ffprobe := flag.String("ffprobe", "ffprobe", "ffprobe binary")
	verbose := flag.Bool("v", false, "log requests and host errors")
	flag.Parse()

	var roots []string
	for _, r := range strings.Split(*media, ",") {
		if r = strings.TrimSpace(r); r != "" {
			roots = append(roots, r)
		}
	}
	host, err := devhost.New(*data, roots)
	if err != nil {
		log.Fatal(err)
	}
	host.FFmpeg, host.FFprobe, host.Verbose = *ffmpeg, *ffprobe, *verbose
	host.Config["ffmpegPath"] = *ffmpeg
	wasmserver.TestHost = host.Call
	wasmserver.Serve(app.Server())
	srv := &devhost.Server{Host: host, WebDir: *web, WebArchive: "web.zip", WSPaths: jf.WebSocketPaths}
	if err := srv.Start(); err != nil {
		log.Fatal(err)
	}
	log.Printf("Jellyfin port (devserver) on %s, data %s, media %v", *addr, *data, host.Roots)
	log.Fatal(srv.ListenAndServe(*addr))
}
