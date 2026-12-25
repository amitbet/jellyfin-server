// Port of MediaBrowser.Providers/Books/{ComicProvider,ComicImageProvider,
// OpenPackagingFormat/EpubProvider,EpubImageProvider}.cs and ProbeProvider.ProbeBook.
package scan

import (
	"archive/tar"
	"archive/zip"
	"encoding/xml"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/dynapp-agent/wasmserver/native"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
	"github.com/amitbet/jellyfin-server/server/naming"
	"github.com/bodgit/sevenzip"
	"github.com/ledongthuc/pdf"
	"github.com/nwaples/rardecode/v2"
)

const (
	maxBookXML     = 1 << 20
	maxBookCover   = 5 << 20
	maxBookEntries = 20000
)

// A small read-ahead buffer amortizes the JSON ABI for archive directories
// and PDF xrefs. Never send a path supplied by the archive to the host.
type bookFile struct {
	name         string
	size, offset int64
	buf          []byte
	reads        int
}

func (f *bookFile) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for len(p) > 0 {
		if off < 0 || off >= f.size {
			return n, io.EOF
		}
		if off < f.offset || off >= f.offset+int64(len(f.buf)) {
			if f.reads >= 1024 {
				return n, io.ErrUnexpectedEOF
			}
			f.reads++
			data, _, err := wasmserver.FS.Read(f.name, off, int(min(128<<10, f.size-off)))
			if err != nil {
				return n, err
			}
			if len(data) == 0 {
				return n, io.ErrUnexpectedEOF
			}
			f.offset, f.buf = off, data
		}
		k := copy(p, f.buf[off-f.offset:])
		n += k
		off += int64(k)
		p = p[k:]
	}
	return n, nil
}

func readBounded(r io.Reader, limit int) []byte {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit+1)))
	if err != nil || len(data) > limit {
		return nil
	}
	return data
}
func zipData(f *zip.File, limit int) []byte {
	if f == nil {
		return nil
	}
	data, err := native.ReadZipFile(f, int64(limit))
	if err != nil {
		return nil
	}
	return data
}

func readEPUB(it *library.Item, z *zip.Reader) []byte {
	files := map[string]*zip.File{}
	var opfPath string
	for _, f := range z.File {
		name := path.Clean(f.Name)
		files[name] = f
		if opfPath == "" && strings.EqualFold(path.Ext(name), ".opf") {
			opfPath = name
		}
	}
	var container struct {
		Roots []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if xml.Unmarshal(zipData(files["META-INF/container.xml"], maxBookXML), &container) == nil {
		for _, root := range container.Roots {
			if files[root.Path] != nil {
				opfPath = root.Path
				break
			}
		}
	}
	meta, cover := opf(zipData(files[opfPath], maxBookXML))
	meta.apply(it)
	if cover == "" {
		return nil
	}
	return zipData(files[path.Join(path.Dir(opfPath), cover)], maxBookCover)
}

type comicArchive struct {
	pages       int64
	coverName   string
	cover, info []byte
}

func (a *comicArchive) add(name string, read func(int) []byte) {
	a.pages++
	name = strings.ToLower(path.Clean(name))
	if path.Base(name) == "comicinfo.xml" && a.info == nil {
		a.info = read(maxBookXML)
		return
	}
	switch path.Ext(name) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp":
	default:
		return
	}
	if strings.TrimSuffix(name, path.Ext(name)) == "cover" {
		name = "!"
	}
	if a.coverName == "" || name < a.coverName {
		if data := read(maxBookCover); len(data) > 0 {
			a.coverName, a.cover = name, data
		}
	}
}
func readComic(it *library.Item, file *bookFile, ext string) []byte {
	var a comicArchive
	switch ext {
	case ".cbz":
		z, err := zip.NewReader(file, file.size)
		if err != nil || len(z.File) > maxBookEntries {
			return nil
		}
		comicComment(z.Comment).apply(it)
		for _, f := range z.File {
			if f.Mode().IsRegular() {
				a.add(f.Name, func(limit int) []byte { return zipData(f, limit) })
			}
		}
	case ".cb7":
		z, err := sevenzip.NewReader(file, file.size)
		if err != nil || len(z.File) > maxBookEntries {
			return nil
		}
		for _, f := range z.File {
			if f.Mode().IsRegular() {
				a.add(f.Name, func(limit int) []byte {
					if f.UncompressedSize > uint64(limit) {
						return nil
					}
					r, err := f.Open()
					if err != nil {
						return nil
					}
					defer r.Close()
					return readBounded(r, limit)
				})
			}
		}
	case ".cbt":
		r := tar.NewReader(io.NewSectionReader(file, 0, file.size))
		for i := 0; i < maxBookEntries; i++ {
			h, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil
			}
			if h.FileInfo().Mode().IsRegular() {
				a.add(h.Name, func(limit int) []byte { return readBounded(r, limit) })
			}
		}
	case ".cbr":
		r, err := rardecode.NewReader(io.NewSectionReader(file, 0, file.size), rardecode.MaxDictionarySize(16<<20))
		if err != nil {
			return nil
		}
		for i := 0; i < maxBookEntries; i++ {
			h, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil
			}
			if !h.IsDir && !h.Encrypted && h.LinkType == 0 {
				a.add(h.Name, func(limit int) []byte { return readBounded(r, limit) })
			}
		}
	}
	if a.pages > 0 {
		it.RunTimeTicks = model.Ptr(a.pages * 10000)
	}
	if len(a.info) > 0 {
		comicXML(a.info).apply(it)
	}
	return a.cover
}

func embeddedBook(it *library.Item, ext string) (cover []byte) {
	// A malformed document must not prevent the scan queue from advancing.
	defer func() {
		if recover() != nil {
			cover = nil
		}
	}()
	if ext == ".epub" {
		it.RunTimeTicks = model.Ptr(int64(library.TicksPerSecond))
	}
	stat, err := wasmserver.FS.Stat(it.Path)
	if err != nil || stat == nil || stat.Size <= 0 {
		return nil
	}
	it.Size = &stat.Size
	file := &bookFile{name: it.Path, size: stat.Size}
	switch ext {
	case ".epub":
		if z, err := zip.NewReader(file, file.size); err == nil && len(z.File) <= maxBookEntries {
			return readEPUB(it, z)
		}
	case ".pdf":
		if doc, err := pdf.NewReader(file, file.size); err == nil {
			if n := doc.NumPage(); n > 0 {
				it.RunTimeTicks = model.Ptr(int64(n) * 10000)
			}
		}
	case ".cbz", ".cb7", ".cbr", ".cbt":
		return readComic(it, file, ext)
	}
	return nil
}

func refreshBook(r *Resolver, it *library.Item) {
	ext := strings.ToLower(naming.Extension(it.Path))
	cover := embeddedBook(it, ext)
	dir, base := naming.DirectoryName(it.Path), naming.FileNameWithoutExtension(it.Path)
	names := []string{base + ".opf", "content.opf", "metadata.opf"}
	comic := strings.HasPrefix(ext, ".cb")
	if comic {
		names = []string{base + ".xml", "ComicInfo.xml"}
	}
	for _, name := range names {
		e := r.lookup(naming.JoinPath(dir, name))
		if e == nil || e.IsDir || e.Size > maxBookXML {
			continue
		}
		data, err := ReadFile(e.Path)
		if err != nil || len(data) > maxBookXML {
			continue
		}
		if comic {
			comicXML(data).apply(it)
		} else {
			m, _ := opf(data)
			m.apply(it)
		}
		break
	}
	if len(cover) == 0 || locked(it, "Images") {
		return
	}
	key := "book-" + it.ID + "-cover"
	if old := it.GetImage("Primary", 0); old != nil && old.Path != "blob:"+key {
		return
	}
	mime := http.DetectContentType(cover)
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "image/bmp":
	default:
		return
	}
	if _, err := wasmserver.Blobs.Put(key, cover, mime); err == nil {
		setImage(it, library.ImageInfo{Path: "blob:" + key, Type: "Primary", DateModified: nowFn()})
	}
}
