package library_test

import (
	"fmt"
	"testing"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

func TestDetailCastQueries(t *testing.T) {
	e := setup(t)
	movie, err := library.GetItem(e.ids["Movies/Alien (1979)/Alien.mkv"])
	if err != nil || movie == nil {
		t.Fatal(err)
	}
	var credits []library.PersonInfo
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("Actor %02d", i)
		person, err := library.GetOrCreateByName(model.KindPerson, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := library.SaveImages(person.ID, []library.ImageInfo{{Type: "Primary", Path: name + ".jpg", BlurHash: "hash"}}); err != nil {
			t.Fatal(err)
		}
		credits = append(credits, library.PersonInfo{Name: name, Type: "Actor"})
	}
	credits = append(credits, library.PersonInfo{Name: "Actor 00", Type: "Director"}, library.PersonInfo{Name: "Missing", Type: "Writer"})
	if err := library.UpdatePeople(movie.ID, credits); err != nil {
		t.Fatal(err)
	}
	host := wasmserver.TestHost
	defer func() { wasmserver.TestHost = host }()
	queries := 0
	wasmserver.TestHost = func(op string, args []byte) []byte {
		if op == "db.query" {
			queries++
		}
		return host(op, args)
	}
	dto, err := library.ToDto(movie, model.DtoOptions{Fields: []string{"People"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d db queries for %d credits", queries, len(dto.People))
	if len(dto.People) != len(credits) || dto.People[0].PrimaryImageTag == "" || dto.People[40].Id != dto.People[0].Id || dto.People[41].Id != library.ByNameID(model.KindPerson, "Missing") || dto.People[41].PrimaryImageTag != "" {
		t.Fatal("incorrect cast images or credit order")
	}
	if queries > 15 {
		t.Fatalf("cast lookups not batched: %d queries", queries)
	}
}
