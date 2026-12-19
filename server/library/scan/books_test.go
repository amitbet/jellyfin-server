package scan_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

func TestBookScan(t *testing.T) {
	e := setup(t)
	dir := e.addLibrary("Books", model.CollectionBooks, "Books")
	var cover bytes.Buffer
	if err := png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	archive := func(name, comment string, files map[string]string) {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		if err := z.SetComment(comment); err != nil {
			t.Fatal(err)
		}
		for path, data := range files {
			w, err := z.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, name), buf.String())
	}
	archive("Novel.epub", "", map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="Text/book.opf"/></rootfiles></container>`,
		"Text/book.opf":          `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>Novel title</dc:title><dc:creator>Lee</dc:creator><dc:date>2001-02-03</dc:date><meta name="calibre:series" content="Anthology"/><meta name="calibre:series_index" content="3.0"/></metadata><manifest><item properties="cover-image" href="../Art/front%20page.png"/></manifest></package>`,
		"Art/front page.png":     cover.String()})
	archive("Issue v02 c03.cbz", `{"ComicBookInfo/1.0":{"tags":["classic"],"series":"Stories"}}`, map[string]string{
		"ComicInfo.xml": `<ComicInfo><Title>Number Three</Title><Writer>A, B</Writer><Genre>Mystery,Drama</Genre></ComicInfo>`,
		"cover.png":     cover.String(), "002.png": cover.String()})
	write(t, filepath.Join(dir, "Other.pdf"), "broken")
	write(t, filepath.Join(dir, "Other.opf"), `<package><metadata><title>Sidecar title</title></metadata></package>`)
	write(t, filepath.Join(dir, "Sound.m4b"), "audio")
	write(t, filepath.Join(dir, "Sound.png"), cover.String())
	var doc bytes.Buffer
	doc.WriteString("%PDF-1.4\n")
	var offsets []int
	for i, obj := range []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 100 100] >>", "<< /Type /Page /Parent 2 0 R >>", "<< /Type /Page /Parent 2 0 R >>"} {
		offsets = append(offsets, doc.Len())
		fmt.Fprintf(&doc, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := doc.Len()
	doc.WriteString("xref\n0 5\n0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&doc, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&doc, "trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	write(t, filepath.Join(dir, "Pages.pdf"), doc.String())
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range []string{"01.png", "02.png"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: int64(cover.Len()), Mode: 0644}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(cover.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "Pages.cbt"), buf.String())
	e.runScan()
	for _, name := range []string{"Pages.pdf", "Pages.cbt"} {
		it, err := library.FindByPath(filepath.Join(dir, name), nil)
		if err != nil || it == nil || it.RunTimeTicks == nil || *it.RunTimeTicks != 20000 || (name == "Pages.cbt" && !it.HasImage("Primary")) {
			t.Fatalf("%s page count or cover: %+v %v", name, it, err)
		}
	}
	novel := e.find(model.KindBook, "Novel title")
	if novel == nil || novel.Data.SeriesName != "Anthology" || novel.IndexNumber == nil || *novel.IndexNumber != 3 || novel.RunTimeTicks == nil || *novel.RunTimeTicks != 10000000 || !novel.HasImage("Primary") {
		e.dump()
		t.Fatalf("epub: %+v", novel)
	}
	comic := e.find(model.KindBook, "Number Three")
	if comic == nil || comic.Data.SeriesName != "Stories" || comic.ParentIndexNumber == nil || *comic.ParentIndexNumber != 2 || comic.IndexNumber == nil || *comic.IndexNumber != 3 || comic.RunTimeTicks == nil || *comic.RunTimeTicks != 30000 || len(comic.Genres) != 2 || !comic.HasImage("Primary") {
		t.Fatalf("comic: %+v", comic)
	}
	if e.find(model.KindBook, "Sidecar title") == nil {
		t.Fatal("missing sidecar")
	}
	audio, err := library.FindByPath(filepath.Join(dir, "Sound.m4b"), nil)
	if err != nil || audio == nil || !audio.HasImage("Primary") {
		e.dump()
		t.Fatalf("audio cover: %v %+v", err, audio)
	}
	ch, err := library.GetChapters(audio.ID)
	if err != nil || len(ch) != 1 || ch[0].Name != "Intro" {
		t.Fatalf("chapters: %+v %v", ch, err)
	}
}
