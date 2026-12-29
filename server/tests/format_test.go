package tests

import (
	"slices"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/format"
)

// TestFormatList holds the whole expected list. A change in the list must be made here too, on purpose.
func TestFormatList(t *testing.T) {
	// These are the five public fields, in the order All must return the formats.
	want := []struct {
		name      string
		kind      format.Kind
		endings   []string
		mediaType string
		opening   format.Opening
	}{
		{"EPUB", "EBOOK", []string{".epub"}, "application/epub+zip", "DIRECT"},
		{"KEPUB", "EBOOK", []string{".kepub.epub", ".kepub"}, "application/epub+zip", "DIRECT"},
		{"PDF", "EBOOK", []string{".pdf"}, "application/pdf", "DIRECT"},
		{"FB2", "EBOOK", []string{".fb2"}, "application/x-fictionbook+xml", "CONVERT"},
		{"FB2_ZIP", "EBOOK", []string{".fb2.zip", ".fbz"}, "application/x-zip-compressed-fb2", "CONVERT"},
		{"TXT", "EBOOK", []string{".txt"}, "text/plain", "CONVERT"},
		{"MARKDOWN", "EBOOK", []string{".md", ".markdown"}, "text/markdown", "CONVERT"},
		{"HTML", "EBOOK", []string{".html", ".htm"}, "text/html", "CONVERT"},
		{"MOBI", "EBOOK", []string{".mobi", ".prc"}, "application/x-mobipocket-ebook", "CONVERT"},
		{"AZW3", "EBOOK", []string{".azw3"}, "application/vnd.amazon.mobi8-ebook", "CONVERT"},
		{"AZW", "EBOOK", []string{".azw"}, "application/vnd.amazon.ebook", "CONVERT"},
		{"DOCX", "EBOOK", []string{".docx"}, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "CONVERT"},
		{"ODT", "EBOOK", []string{".odt"}, "application/vnd.oasis.opendocument.text", "CONVERT"},
		{"RTF", "EBOOK", []string{".rtf"}, "application/rtf", "CONVERT"},
		{"LIT", "EBOOK", []string{".lit"}, "application/x-ms-reader", "DOWNLOAD_ONLY"},
		{"PDB", "EBOOK", []string{".pdb"}, "application/vnd.palm", "DOWNLOAD_ONLY"},
		{"DJVU", "EBOOK", []string{".djvu", ".djv"}, "image/vnd.djvu", "DOWNLOAD_ONLY"},
		{"KFX", "EBOOK", []string{".kfx"}, "application/octet-stream", "DOWNLOAD_ONLY"},
		{"M4B", "AUDIOBOOK", []string{".m4b"}, "audio/mp4", "PLAY"},
		{"M4A", "AUDIOBOOK", []string{".m4a"}, "audio/mp4", "PLAY"},
		{"MP3", "AUDIOBOOK", []string{".mp3"}, "audio/mpeg", "PLAY"},
		{"FLAC", "AUDIOBOOK", []string{".flac"}, "audio/flac", "PLAY"},
		{"OGG", "AUDIOBOOK", []string{".ogg", ".oga"}, "audio/ogg", "PLAY"},
		{"OPUS", "AUDIOBOOK", []string{".opus"}, "audio/ogg", "PLAY"},
		{"WMA", "AUDIOBOOK", []string{".wma"}, "audio/x-ms-wma", "DOWNLOAD_ONLY"},
		{"AAX", "AUDIOBOOK", []string{".aax"}, "audio/vnd.audible.aax", "DOWNLOAD_ONLY"},
	}

	check := func(got []format.Format) {
		t.Helper()

		if len(got) != len(want) {
			t.Fatalf("All() has %d formats, want %d", len(got), len(want))
		}

		for i, w := range want {
			f := got[i]

			if f.Name != w.name || f.Kind != w.kind || !slices.Equal(f.Endings, w.endings) || f.MediaType != w.mediaType || f.Opening != w.opening {
				t.Errorf("All()[%d] = {%q %q %q %q %q}, want %+v", i, f.Name, f.Kind, f.Endings, f.MediaType, f.Opening, w)
			}
		}
	}

	got := format.All()
	check(got)

	// The first format has one ending. Changing that ending and replacing the format must stay local to this call.
	if len(got[0].Endings) > 0 {
		got[0].Endings[0] = ".changed"
	}

	got[0] = format.Format{}
	check(format.All())
}

// TestFormatNamesAndEndingsOnce checks that no ending belongs to two formats.
func TestFormatNamesAndEndingsOnce(t *testing.T) {
	names := map[string]bool{}
	// The key is an ending such as ".epub". The value is the format that already claimed it.
	endings := map[string]string{}

	for _, f := range format.All() {
		if names[f.Name] {
			t.Errorf("duplicate format name %q", f.Name)
		}

		names[f.Name] = true

		if got, ok := format.Get(f.Name); !ok || got.Name != f.Name || got.MediaType != f.MediaType {
			t.Errorf("Get(%q) = %q, %v, want the same format", f.Name, got.Name, ok)
		}

		for _, ending := range f.Endings {
			if other, ok := endings[ending]; ok {
				t.Errorf("ending %q occurs for both %q and %q", ending, other, f.Name)
			}

			endings[ending] = f.Name

			if !strings.HasPrefix(ending, ".") || strings.ToLower(ending) != ending {
				t.Errorf("%s ending %q must start with a dot and be lower case", f.Name, ending)
			}

			if got, ok := format.ByName("x" + ending); !ok || got.Name != f.Name {
				t.Errorf("ByName(%q) = %q, %v, want %q, true", "x"+ending, got.Name, ok, f.Name)
			}
		}
	}
}

// TestFormatByName checks difficult names, and that comics, videos and pictures are not books.
func TestFormatByName(t *testing.T) {
	// Get wants the exact name from the database, not a file ending.
	for _, name := range []string{"", "epub", ".epub", "CBZ"} {
		if got, ok := format.Get(name); ok {
			t.Errorf("Get(%q) = %q, true, want false", name, got.Name)
		}
	}

	for _, tc := range []struct {
		name string
		want string
	}{
		{"Herbert/Dune.EPUB", "EPUB"},
		{"a.b/c.d.epub", "EPUB"},
		{"x.kepub.epub", "KEPUB"},
		{"X.FB2.ZIP", "FB2_ZIP"},
		// E9 is one byte in this name. The ending still identifies the book.
		{"caf\xe9.epub", "EPUB"},
	} {
		if got, ok := format.ByName(tc.name); !ok || got.Name != tc.want {
			t.Errorf("ByName(%q) = %q, %v, want %q, true", tc.name, got.Name, ok, tc.want)
		}
	}

	for _, name := range []string{
		".epub", "folder/.mp3", "epub", "a.epub/readme", "a.zip", "x.epub.part", "", "/",
		// Each of these files has a name before its unsupported ending.
		"x.cbz", "x.cbr", "x.cb7", "x.cbt", "x.zip", "x.mp4", "x.mkv", "x.avi", "x.jpg", "x.png", "x.opf", "x.nfo",
	} {
		if got, ok := format.ByName(name); ok {
			t.Errorf("ByName(%q) = %q, true, want false", name, got.Name)
		}
	}
}

type formatHead struct {
	name string
	head string
	// These are space-separated format names. Every unlisted format must report Differs.
	matches string
	unsure  string
}

// formatHeads gives hand-made starts of files with the right answer for each format.
func formatHeads() []formatHead {
	// The ZIP mark and 22 more bytes reach byte 26, where two little-endian lengths go before the name at byte 30.
	zip := "PK\x03\x04" + strings.Repeat("\x00", 22)
	// "mimetype" is eight bytes. The extra field length puts the media type at byte 38 or 43.
	mimetype := zip + "\x08\x00\x00\x00mimetype"
	mimetypeExtra := zip + "\x08\x00\x05\x00mimetype\xfe\xca\x01\x00\x00"
	// Sixty bytes go before the Palm type and creator. Twenty-eight bytes go before the first Ogg packet here.
	palm := strings.Repeat("\x00", 60)
	ogg := "OggS" + strings.Repeat("\x00", 22) + "\x01\x08"
	// The MP4 size starts with zero, and the box type and brand start at bytes 4 and 8.
	mp4 := "\x00\x00\x00\x18ftyp"
	// These formats are unsure when the head has no mark they recognize or reject.
	const unknown = "FB2 TXT MARKDOWN HTML AZW PDB KFX M4B M4A MP3"

	return []formatHead{
		{"epub", mimetype + "application/epub+zip", "EPUB KEPUB", "FB2_ZIP DOCX ODT KFX"},
		{"epub with extra field", mimetypeExtra + "application/epub+zip", "EPUB KEPUB", "FB2_ZIP DOCX ODT KFX"},
		{"odt", mimetype + "application/vnd.oasis.opendocument.text", "ODT", "EPUB KEPUB FB2_ZIP DOCX KFX"},
		{"plain zip", zip + "\x13\x00\x00\x00[Content_Types].xml", "", "EPUB KEPUB FB2_ZIP DOCX ODT KFX"},
		{"fb2 zip", zip + "\x08\x00\x00\x00book.FB2", "FB2_ZIP", "EPUB KEPUB DOCX ODT KFX"},
		// A PDF mark at byte zero is foreign to other formats. At byte 100 only PDF uses it.
		{"pdf at zero", "%PDF-1.7", "PDF", ""},
		{"pdf at 100", strings.Repeat("?", 100) + "%PDF-1.7", "PDF", unknown},
		// Byte 1024 is just after the first 1024 bytes, so even PDF rejects this head.
		{"pdf at 1024", strings.Repeat("?", 1024) + "%PDF-1.7", "", unknown},
		{"bookmobi", palm + "BOOKMOBI", "MOBI AZW3 AZW PDB", ""},
		{"textread", palm + "TEXtREAd", "MOBI PDB", ""},
		{"rtf", "{\\rtf1", "RTF", ""},
		{"lit", "ITOLITLS", "LIT", ""},
		{"djvu", "AT&TFORM", "DJVU", ""},
		{"flac", "fLaC", "FLAC", ""},
		{"vorbis", ogg + "\x01vorbis\x00", "OGG", "OPUS"},
		{"opus", ogg + "OpusHead", "OGG OPUS", ""},
		{"wma", "\x30\x26\xb2\x75", "WMA", ""},
		{"mp4 audiobook", mp4 + "M4B ", "M4B M4A", "AAX"},
		{"audible", mp4 + "aax ", "AAX", ""},
		{"id3", "ID3", "MP3", "FB2 TXT MARKDOWN HTML AZW PDB KFX FLAC OGG OPUS"},
		// FF FB is a Layer III frame. FF FE is a UTF-16 byte order mark, and FF F1 is an AAC start.
		{"mp3 frame", "\xff\xfb", "MP3", "FB2 TXT MARKDOWN HTML AZW PDB KFX M4B M4A"},
		{"utf16 text", "\xff\xfeh\x00i\x00", "", unknown},
		{"aac", "\xff\xf1", "", unknown},
		{"web page error", "<!DOCTYPE html><title>File unavailable</title>", "HTML", "TXT MARKDOWN"},
		{"fb2", "<?xml version=\"1.0\"?>\n<FictionBook>", "FB2", "TXT MARKDOWN HTML AZW PDB KFX M4B M4A MP3"},
		{"text about pdf", "A PDF starts with %PDF-1.7", "PDF", unknown},
		{"text about mp4", "The ftyp box", "", unknown},
		{"plain text", "A book begins here.\n", "", unknown},
		// A head of 4096 zero bytes can be MP3 padding. Zero bytes of input reject every format.
		{"zeros", strings.Repeat("\x00", 4096), "", "MP3"},
		{"empty", "", "", ""},
	}
}

// TestFormatCheckTable tries every start of a file with every format. A PDF that is called x.epub must be noticed.
func TestFormatCheckTable(t *testing.T) {
	formats := format.All()

	for _, tc := range formatHeads() {
		head := []byte(tc.head)
		matches, unsure := strings.Fields(tc.matches), strings.Fields(tc.unsure)

		for _, f := range formats {
			want := format.Differs

			switch {
			case slices.Contains(matches, f.Name):
				want = format.Matches
			case slices.Contains(unsure, f.Name):
				want = format.Unsure
			}

			if got := f.Check(head); got != want {
				t.Errorf("%s.Check(%s) = %s, want %s", f.Name, tc.name, got, want)
			}
		}
	}
}

// TestFormatCheckAnyLength cuts every start off at every length. A check that reads past the end would crash the server.
func TestFormatCheckAnyLength(t *testing.T) {
	heads := formatHeads()

	for _, f := range format.All() {
		if got := f.Check(nil); got != format.Differs {
			t.Errorf("%s.Check(nil) = %s, want differs", f.Name, got)
		}

		for _, tc := range heads {
			head := []byte(tc.head)

			// The slice starts at byte zero and includes every length up to the full head.
			for n := 0; n <= len(head); n++ {
				got := f.Check(head[:n:n])

				if got != format.Unsure && got != format.Matches && got != format.Differs {
					t.Errorf("%s.Check(%s at length %d) = %d, want a valid result", f.Name, tc.name, n, got)
				}
			}
		}
	}
}

// TestFormatResultText checks the words that are shown to people.
func TestFormatResultText(t *testing.T) {
	// The three results have values 0, 1 and 2 in this order.
	for i, tc := range []struct {
		result format.Result
		text   string
	}{
		{format.Unsure, "unsure"},
		{format.Matches, "matches"},
		{format.Differs, "differs"},
	} {
		if int(tc.result) != i || tc.result.String() != tc.text {
			t.Errorf("result %d has text %q, want result %d with text %q", tc.result, tc.result.String(), i, tc.text)
		}
	}
}
