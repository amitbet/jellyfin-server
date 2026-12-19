// Port of M3UTunerHost, M3uParser and XmlTvListingsProvider. The host can
// read approved local files but cannot open arbitrary tuner connections.
package library

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

type tvSource struct{ Id, Type, Url, Path string }
type tvOptions struct{ TunerHosts, ListingProviders []tvSource }
type tvChannel struct {
	Id, Name, Number, External, URL, Media        string
	ProgramId, Title, Description, Rating, Genres string
	Start, Stop                                   int64
}

// Use the same current programme for channel visibility and playback by ID.
// The correlated lookup uses IX_TvGuide_Channel without a host call per row.
const currentChannels = `SELECT c.*,p.Id AS ProgramId,p.Title,p.Description,p.Rating,p.Genres,p.Start,p.Stop
 FROM TvChannels c LEFT JOIN TvGuide p ON p.Id=(SELECT t.Id FROM TvGuide t
 WHERE t.External=c.External AND t.Start<=unixepoch() AND t.Stop>unixepoch() ORDER BY t.Start DESC LIMIT 1)`

type tvProgram struct {
	Channel string   `xml:"channel,attr"`
	Start   string   `xml:"start,attr"`
	Stop    string   `xml:"stop,attr"`
	Title   string   `xml:"title"`
	Desc    string   `xml:"desc"`
	Rating  string   `xml:"rating>value"`
	Genres  []string `xml:"category"`
}

func init() {
	jf.AddMigration("1206_livetv",
		"CREATE TABLE IF NOT EXISTS TvChannels(Id TEXT PRIMARY KEY,Name TEXT,Number TEXT,External TEXT,URL TEXT,Media TEXT)",
		"CREATE TABLE IF NOT EXISTS TvGuide(Id TEXT PRIMARY KEY,External TEXT,Start INTEGER,Stop INTEGER,Title TEXT,Description TEXT,Rating TEXT,Genres TEXT)",
		"CREATE INDEX IF NOT EXISTS IX_TvGuide_Channel ON TvGuide(External,Start,Stop)",
		"CREATE TABLE IF NOT EXISTS TvImport(Stamp TEXT PRIMARY KEY)")
	var next int64
	jf.AddJob(&jf.Job{Name: "Live TV guide", DeferDuringPlayback: true, Run: func(now int64) (int64, error) {
		if now < next {
			return 0, nil
		}
		next = now + 300000
		var opt tvOptions
		if err := jf.NamedConfig("livetv", &opt); err != nil {
			return 0, err
		}
		if len(opt.TunerHosts)+len(opt.ListingProviders) == 0 && !tvEnabled() {
			return 0, nil
		}
		return 0, refreshTV(opt, false)
	}})
}

func tvEnabled() bool {
	var row struct{ Id string }
	ok, _ := jf.QueryOne(&row, "SELECT Id FROM TvChannels LIMIT 1")
	return ok
}

func tvPath(src tvSource) (string, error) {
	ext := strings.ToLower(filepath.Ext(src.Url))
	if strings.EqualFold(src.Type, "m3u") && (ext == ".m3u" || ext == ".m3u8") {
		return src.Url, nil
	}
	if strings.EqualFold(src.Type, "xmltv") && strings.EqualFold(filepath.Ext(src.Path), ".xml") {
		return src.Path, nil
	}
	return "", jf.BadRequest("Select a local M3U playlist or XMLTV .xml guide in an approved media folder")
}

// Refresh in one transaction so a malformed replacement cannot erase a guide.
func refreshTV(opt tvOptions, force bool) error {
	var stamp strings.Builder
	sources := append(append([]tvSource{}, opt.TunerHosts...), opt.ListingProviders...)
	for _, src := range sources {
		name, err := tvPath(src)
		if err != nil {
			return err
		}
		st, err := wasmserver.FS.Stat(name)
		if err != nil || st == nil || st.IsDir || st.Size > 8<<20 {
			return jf.BadRequest("Live TV source unavailable or larger than 8 MiB")
		}
		fmt.Fprintf(&stamp, "%q:%q:%d:%d;", src.Id, name, st.Size, st.MtimeMs)
	}
	key := jf.MD5ID(stamp.String())
	if !force {
		var row struct{ Stamp string }
		if ok, err := jf.QueryOne(&row, "SELECT Stamp FROM TvImport WHERE Stamp=?", key); ok || err != nil {
			return err
		}
	}
	return InTx(func() error {
		for _, table := range []string{"TvChannels", "TvGuide", "TvImport"} {
			if _, err := jf.Exec("DELETE FROM " + table); err != nil {
				return err
			}
		}
		for _, src := range sources {
			name, _ := tvPath(src)
			var buf bytes.Buffer
			for {
				chunk, size, err := wasmserver.FS.Read(name, int64(buf.Len()), 256<<10)
				if err != nil || size > 8<<20 || len(chunk) == 0 {
					return jf.BadRequest("Cannot read Live TV source")
				}
				buf.Write(chunk)
				if int64(buf.Len()) >= size {
					break
				}
			}
			if strings.EqualFold(src.Type, "m3u") {
				if err := importChannels(src.Id, &buf); err != nil {
					return err
				}
			} else if err := importGuide(&buf); err != nil {
				return err
			}
		}
		_, err := jf.Exec("INSERT INTO TvImport VALUES(?)", key)
		return err
	})
}

var tvAttr = regexp.MustCompile(`([a-zA-Z0-9-]+)="([^"]*)"`)

func importChannels(host string, r io.Reader) error {
	scan := bufio.NewScanner(r)
	var ch tvChannel
	count := 0
	for scan.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scan.Text(), "\ufeff"))
		if strings.HasPrefix(line, "#EXTINF:") {
			meta, title, _ := strings.Cut(line, ",")
			ch = tvChannel{Name: strings.TrimSpace(title), Media: "Video"}
			for _, a := range tvAttr.FindAllStringSubmatch(meta, -1) {
				switch strings.ToLower(a[1]) {
				case "tvg-id":
					ch.External = a[2]
				case "tvg-name":
					if ch.Name == "" {
						ch.Name = a[2]
					}
				case "tvg-chno", "channel-number":
					ch.Number = a[2]
				case "radio":
					if strings.EqualFold(a[2], "true") {
						ch.Media = "Audio"
					}
				}
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			ch = tvChannel{}
			continue
		}
		count++
		if ch.Number == "" {
			ch.Number = strconv.Itoa(count)
		}
		if ch.Name == "" {
			ch.Name = "Channel " + ch.Number
		}
		if ch.Media == "" {
			ch.Media = "Video"
		}
		if ch.External == "" {
			ch.External = ch.Name
		}
		id := "f12c" + jf.MD5ID(host + "\x00" + ch.External + "\x00" + ch.Number)[4:]
		if _, err := jf.Exec("INSERT OR REPLACE INTO TvChannels VALUES(?,?,?,?,?,?)", id, ch.Name, ch.Number, ch.External, u.String(), ch.Media); err != nil {
			return err
		}
		ch = tvChannel{}
	}
	if scan.Err() != nil || count == 0 {
		return jf.BadRequest("Playlist contains no usable HTTP channels or has an oversized line")
	}
	return nil
}

func guideDate(s string) (time.Time, error) {
	if len(s) == 14 {
		s += " +0000"
	}
	return time.Parse("20060102150405 -0700", s)
}
func importGuide(r io.Reader) error {
	dec := xml.NewDecoder(r)
	valid := false
	var values []string
	var args []any
	flush := func() error {
		if len(values) == 0 {
			return nil
		}
		_, err := jf.Exec("INSERT OR REPLACE INTO TvGuide VALUES "+strings.Join(values, ","), args...)
		values = nil
		args = nil
		return err
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return jf.BadRequest("Invalid XMLTV guide")
		}
		tag, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if tag.Name.Local == "tv" {
			valid = true
		}
		if tag.Name.Local != "programme" {
			continue
		}
		var p tvProgram
		if err := dec.DecodeElement(&p, &tag); err != nil {
			return jf.BadRequest("Invalid XMLTV programme")
		}
		start, e1 := guideDate(p.Start)
		stop, e2 := guideDate(p.Stop)
		if e1 != nil || e2 != nil || !stop.After(start) || p.Title == "" || p.Channel == "" {
			continue
		}
		genres, _ := json.Marshal(p.Genres)
		values = append(values, "(?,?,?,?,?,?,?,?)")
		args = append(args, jf.MD5ID(p.Channel+start.UTC().String()), p.Channel, start.Unix(), stop.Unix(), p.Title, p.Desc, p.Rating, string(genres))
		if len(values) >= 64 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if !valid {
		return jf.BadRequest("Expected an XMLTV guide")
	}
	return flush()
}

func (ch tvChannel) item() *Item {
	it := &Item{ID: ch.Id, Name: ch.Name, Path: ch.URL, Kind: model.KindLiveTvChannel, MediaType: ch.Media, OfficialRating: ch.Rating, UnratedType: "LiveTvChannel"}
	it.Data.Container = "ts"
	if u, err := url.Parse(ch.URL); err == nil && strings.EqualFold(filepath.Ext(u.Path), ".m3u8") {
		it.Data.Container = "m3u8"
	}
	return it
}
