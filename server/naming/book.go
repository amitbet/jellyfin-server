// Port of Emby.Naming/Book/BookFileNameParser.cs.
package naming

import (
	"regexp"
	"strconv"
	"strings"
)

type BookInfo struct {
	Name, Series        string
	Index, Volume, Year *int
}

var bookPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^(.+?)(?:\s\(\d{4}\))?\s#(\d+)(?:\.0)?(?:\s\(of\s\d+\))?(?:\s\((\d{4})\))?$`),
	regexp.MustCompile(`^(.+?)\s\((.+?),\s#(\d+)\)(?:\.0)?(?:\s\((\d{4})\))?$`),
	regexp.MustCompile(`^(\d+)(?:\.0)?\s-\s(.+?)(?:\s\((\d{4})\))?$`),
	regexp.MustCompile(`^(.*)\((\d{4})\)`),
}
var comicNumbers = regexp.MustCompile(`^.+?(?:\sv(\d+))?(?:\sc(\d+))?$`)

func ParseBook(name string) BookInfo {
	num := func(s string) *int {
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return nil
		}
		v := int(n)
		return &v
	}
	b := BookInfo{Name: name}
	for i, re := range bookPatterns {
		m := re.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		b.Year = num(m[len(m)-1])
		switch i {
		case 0:
			b.Name, b.Series, b.Index = "", m[1], num(m[2])
		case 1:
			b.Name, b.Series, b.Index = m[1], m[2], num(m[3])
		case 2:
			b.Name, b.Index = m[2], num(m[1])
		case 3:
			b.Name = m[1]
		}
		break
	}
	b.Name, b.Series = strings.TrimSpace(b.Name), strings.TrimSpace(b.Series)
	if m := comicNumbers.FindStringSubmatch(b.Name); m != nil {
		b.Volume = num(m[1])
		if b.Index == nil {
			b.Index = num(m[2])
		}
	}
	return b
}
