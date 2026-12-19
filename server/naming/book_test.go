package naming

import "testing"

func TestBookNames(t *testing.T) {
	for _, tc := range []struct {
		input, name, series string
		index, year         int
	}{
		{"Sherlock Holmes (1887) #1 (of 4) (1887)", "", "Sherlock Holmes", 1, 1887},
		{"A Study in Scarlet (Sherlock Holmes, #1) (1887)", "A Study in Scarlet", "Sherlock Holmes", 1, 1887},
		{"00 - Dracula's Guest (1914)", "Dracula's Guest", "", 0, 1914},
		{"2.0 - Twenty Thousand Leagues Under the Sea", "Twenty Thousand Leagues Under the Sea", "", 2, -1},
		{"2.1 - The Blockade Runners", "2.1 - The Blockade Runners", "", -1, -1},
	} {
		b := ParseBook(tc.input)
		val := func(n *int) int {
			if n == nil {
				return -1
			}
			return *n
		}
		if b.Name != tc.name || b.Series != tc.series || val(b.Index) != tc.index || val(b.Year) != tc.year {
			t.Errorf("%s: %+v", tc.input, b)
		}
	}
}
