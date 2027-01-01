package tests

import (
	"testing"

	"github.com/7DedSins/Almagest/server/internal/names"
)

func TestNamesTitle(t *testing.T) {
	for _, tc := range [][3]string{
		// What the book says, the name of its file, what people see.
		{"Dune", "x.epub", "Dune"},
		{"", "Dune.epub", "Dune"},
		{"[Title here]", "The_Last_Star.epub", "The Last Star"},
		{"<Unknown>", "dir.name v2.epub", "dir.name v2"},
		{"UNTITLED", "A.B.kepub.epub", "A.B"},
		{"A_Fire_in_the_Dark_Kobo", "x.epub", "A Fire in the Dark"},
		{"snake_case and words", "x.epub", "snake_case and words"},
		{"", "_BooksSite.com_The_Wall_-_Ann_One.epub", "The Wall - Ann One"},
		{"The Wall (books-site.org)", "x.epub", "The Wall"},
		{"[www.books.net] The Wall", "x.epub", "The Wall"},
		// A website in the middle of a title is the title.
		{"How amazon.com changed us", "x.epub", "How amazon.com changed us"},
		{"Date Night [LN] [Complete] [EPUB]", "x.epub", "Date Night"},
		{"Date Night [Volume 1-16] [v2]", "x.epub", "Date Night"},
		{"Date Night [Director's Cut]", "x.epub", "Date Night [Director's Cut]"},
		{"Martial Star (0001-0116) - v01 - The Rise", "x.epub", "Martial Star (0001-0116) - v01 - The Rise"},
		{"  A   b  ", "x.epub", "A b"},
		{"---", "---.epub", "---"},
		{"[LN]", "x.epub", "[LN]"},
		{"1984", "x.epub", "1984"},
		{"\u732b[EPUB]", "x.epub", "\u732b"},
	} {
		if got := names.Title(tc[0], tc[1]); got != tc[2] {
			t.Errorf("Title(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

func TestNamesFolder(t *testing.T) {
	for raw, want := range map[string]string{
		"Ecstasy Online [LN] [Volume1-8] [Complete] [Epub]": "Ecstasy Online", "Explorer - Reborn [Some Press] [Somebody]": "Explorer - Reborn",
		"[Press] Explorer": "[Press] Explorer", "[Only]": "[Only]", "my_books": "my books", "Chinese & Japanese": "Chinese & Japanese", "Kaifuku [WN]": "Kaifuku", "A": "A",
	} {
		if got := names.Folder(raw); got != want {
			t.Errorf("Folder(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNamesNumber(t *testing.T) {
	for name, want := range map[string]float64{
		"Star v03 - Rising": 3, "Star (0001-0116) - v01 - The Rise": 1, "Star, Vol. 12.5 - x": 12.5, "Star volume 7": 7, "Star Book 4": 4, "Star_Oath_5_Rebellion (Book 6)": 6,
		"Absolute Star 07": 7, "Return_of_the_Star_2": 2, "Star 01_[epub]": 1, "Star vol 1 Premium": 1, "Star #9": 9, "Star Part 2": 2, "Star vol.14.5": 14.5, "Milk Star vol 3": 3,
		"Star 04": 4, "Star 10 [Press]": 10, "_Star_Wall_1_-_Ann_One": 1, "The Wall (Star Book 4)": 4, "Star 2 - Ann One 7": 7,
		// None.
		"Star": -1, "1984": -1, "Star 1984": -1, "Star Extra 1 (Dark)": -1, "Star 2 and the Wall": -1, "Star (0001-0116)": -1, "Star IV": -1, "Revolver 3000": -1, "Star-7": -1, "Star 1999 - Ann One": -1, "Star DX3 - Cross": -1, "Star - 25(Twenty Five) at": -1, "": -1,
	} {
		got, ok := names.Number(name)

		if !ok {
			got = -1
		}

		if got != want {
			t.Errorf("Number(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestNamesPerson(t *testing.T) {
	for raw, want := range map[string]string{
		"Ann One": "Ann One", "---": "", "<unknown>": "", "Unknown Author": "", "Ann One -": "Ann One", "-, Ann": "Ann", "-90\u00b0": "90\u00b0", "ann_one": "ann one",
		"ePub created by Somebody": "", "N/A": "", "  ": "", "\u5fd8\u8bed": "\u5fd8\u8bed", "Anonymous": "Anonymous", "Author Anne": "Author Anne",
	} {
		if got := names.Person(raw); got != want {
			t.Errorf("Person(%q) = %q, want %q", raw, got, want)
		}
	}

	same := [][]string{{"Ann B. One", "One, Ann B.", "ANN B. ONE", "ann b one", "Ann  B.One"}, {"\u00c9mile Zola", "\u00e9mile zola"}}

	for _, group := range same {
		for _, name := range group {
			if names.PersonKey(name) != names.PersonKey(group[0]) {
				t.Errorf("PersonKey(%q) = %q, want the one of %q", name, names.PersonKey(name), group[0])
			}
		}
	}

	// Different people stay different, also when they share words.
	for _, two := range [][2]string{{"James Scott", "Scott James"}, {"Ann One", "Ann One Jr"}, {"Ann, Bob, Cy", "Bob Cy Ann"}, {"Emile Zola", "\u00c9mile Zola"}} {
		if names.PersonKey(two[0]) == names.PersonKey(two[1]) {
			t.Errorf("%q and %q have the same key", two[0], two[1])
		}
	}

	for _, tc := range []struct {
		a, b string
		want bool
	}{{"Ann One", "One, Ann", true}, {"One, Ann", "Ann One", false}, {"Ann One", "ANN ONE", true}, {"ann one", "Ann One", false}, {"Ann One", "Ann One", false}, {"ANN ONE", "One, Ann", true}} {
		if got := names.Better(tc.a, tc.b); got != tc.want {
			t.Errorf("Better(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}

func TestNamesSortKey(t *testing.T) {
	for raw, want := range map[string]string{"Vol 2": "Vol 000002", "Vol 10.5": "Vol 000010.000005", "1234567": "1234567", "Star": "Star", "": ""} {
		if got := names.SortKey(raw); got != want {
			t.Errorf("SortKey(%q) = %q, want %q", raw, got, want)
		}
	}
}
