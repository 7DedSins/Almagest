// Package format knows every kind of book file that Almagest lists: its name, its endings and its first bytes.
package format

import (
	"bytes"
	"path"
	"slices"
	"strings"
)

// HeadSize is how much of a file Check wants to see: the first 4096 bytes, or the whole file when it is shorter.
const HeadSize = 4096

// Kind says whether people read a format or listen to it.
type Kind string

const (
	Ebook     Kind = "EBOOK"
	Audiobook Kind = "AUDIOBOOK"
)

// Opening says how a format will be opened. This is the plan. It does not mean that it already works.
type Opening string

const (
	Direct       Opening = "DIRECT"        // The web reader shows the file itself.
	Convert      Opening = "CONVERT"       // Almagest makes an EPUB from it first.
	Play         Opening = "PLAY"          // The browser plays it.
	DownloadOnly Opening = "DOWNLOAD_ONLY" // Almagest cannot show it, only hand it over.
)

// Result is the answer of Check.
type Result int

const (
	Unsure  Result = iota // The first bytes do not settle it. A text file, for example, has no mark. iota makes this 0.
	Matches               // The first bytes fit the ending.
	Differs               // The file certainly is something else than its ending says.
)

// String gives "unsure", "matches" or "differs" when a Result is printed.
func (r Result) String() string {
	switch r {
	case Matches:
		return "matches"
	case Differs:
		return "differs"
	default:
		return "unsure"
	}
}

// Format is one line of the list below.
type Format struct {
	Name      string   // "EPUB", the text saved in the format columns of the database.
	Kind      Kind     // Ebook
	Endings   []string // ".epub", in lower case.
	MediaType string   // "application/epub+zip", what a browser is told when it downloads the file.
	Opening   Opening  // Direct
	check     func(head []byte) Result
}

// formats is the only list of formats. Every other part of Almagest looks here, so a file that is listed can also be
// downloaded under the right type. Comics and videos are left out on purpose.
var formats = []Format{
	{"EPUB", Ebook, []string{".epub"}, "application/epub+zip", Direct, insideZip(mimetype("application/epub+zip"))},
	{"KEPUB", Ebook, []string{".kepub.epub", ".kepub"}, "application/epub+zip", Direct, insideZip(mimetype("application/epub+zip"))},
	{"PDF", Ebook, []string{".pdf"}, "application/pdf", Direct, mustHave(pdf)},
	{"FB2", Ebook, []string{".fb2"}, "application/x-fictionbook+xml", Convert, mayHave(fictionBook)},
	{"FB2_ZIP", Ebook, []string{".fb2.zip", ".fbz"}, "application/x-zip-compressed-fb2", Convert, insideZip(fb2Name)},
	{"TXT", Ebook, []string{".txt"}, "text/plain", Convert, checkText},
	{"MARKDOWN", Ebook, []string{".md", ".markdown"}, "text/markdown", Convert, checkText},
	{"HTML", Ebook, []string{".html", ".htm"}, "text/html", Convert, mayHave(webPage)},
	{"MOBI", Ebook, []string{".mobi", ".prc"}, "application/x-mobipocket-ebook", Convert, mustHave(palm)},
	{"AZW3", Ebook, []string{".azw3"}, "application/vnd.amazon.mobi8-ebook", Convert, mustHave(mobi)},
	{"AZW", Ebook, []string{".azw"}, "application/vnd.amazon.ebook", Convert, mayHave(mobi)},
	{"DOCX", Ebook, []string{".docx"}, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Convert, insideZip(noMark)},
	{"ODT", Ebook, []string{".odt"}, "application/vnd.oasis.opendocument.text", Convert, insideZip(mimetype("application/vnd.oasis.opendocument.text"))},
	{"RTF", Ebook, []string{".rtf"}, "application/rtf", Convert, mustHave(rtf)},
	{"LIT", Ebook, []string{".lit"}, "application/x-ms-reader", DownloadOnly, mustHave(lit)},
	{"PDB", Ebook, []string{".pdb"}, "application/vnd.palm", DownloadOnly, mayHave(palm)},
	{"DJVU", Ebook, []string{".djvu", ".djv"}, "image/vnd.djvu", DownloadOnly, mustHave(djvu)},
	{"KFX", Ebook, []string{".kfx"}, "application/octet-stream", DownloadOnly, checkKFX},
	{"M4B", Audiobook, []string{".m4b"}, "audio/mp4", Play, checkMP4},
	{"M4A", Audiobook, []string{".m4a"}, "audio/mp4", Play, checkMP4},
	{"MP3", Audiobook, []string{".mp3"}, "audio/mpeg", Play, mayHave(mp3)},
	{"FLAC", Audiobook, []string{".flac"}, "audio/flac", Play, afterID3(flac)},
	{"OGG", Audiobook, []string{".ogg", ".oga"}, "audio/ogg", Play, afterID3(ogg)},
	{"OPUS", Audiobook, []string{".opus"}, "audio/ogg", Play, checkOpus},
	{"WMA", Audiobook, []string{".wma"}, "audio/x-ms-wma", DownloadOnly, mustHave(wma)},
	{"AAX", Audiobook, []string{".aax"}, "audio/vnd.audible.aax", DownloadOnly, checkAAX},
}

// All returns a copy of the list. A caller that changes it does not change the list itself.
func All() []Format {
	list := slices.Clone(formats)

	for i := range list {
		// Clone copies the lines, but both copies of a line would still share one Endings slice.
		list[i].Endings = slices.Clone(list[i].Endings)
	}

	return list
}

// Get finds a format by its own name, for example "EPUB" from the format column of the database.
func Get(name string) (Format, bool) {
	for _, f := range formats {
		if f.Name == name {
			return f, true
		}
	}

	return Format{}, false
}

// ByName finds the format of a file by its ending. "Herbert/Dune.EPUB" gives EPUB, and "cover.jpg" gives false.
// It reads no file, so a scan of slow storage needs only the names.
func ByName(name string) (Format, bool) {
	found, length := longestEnding(path.Base(name))

	return found, length > 0
}

// Title makes a title from a file name, for a book that does not say its own: "Herbert/Dune.kepub.epub" gives "Dune".
func Title(name string) string {
	base := path.Base(name)
	_, length := longestEnding(base)

	if length > 0 {
		// This cuts the original name and not the one in lower case. "İ" has 2 bytes and becomes 3 in lower case, but an ending always keeps its length.
		if title := strings.TrimSpace(base[:len(base)-length]); title != "" {
			return title
		}
	}

	return base
}

// longestEnding finds the format of a file name, and the length of its ending: "Dune.EPUB" gives EPUB and 5. No format gives 0.
func longestEnding(base string) (Format, int) {
	// lower is "dune.epub".
	lower := strings.ToLower(base)
	var found Format
	longest := 0

	for _, f := range formats {
		for _, ending := range f.Endings {
			// "x.kepub.epub" ends with ".epub" and with ".kepub.epub". The longer one is KEPUB, and it wins.
			// A file that is only called ".epub" has no name before the ending. It is a hidden file, not a book.
			if strings.HasSuffix(lower, ending) && len(base) > len(ending) && len(ending) > longest {
				found, longest = f, len(ending)
			}
		}
	}

	return found, longest
}

// Check compares the first bytes of a file with its format. The file stays in the library whatever the answer is.
func (f Format) Check(head []byte) Result {
	// A copy to a cloud drive that stopped can leave an empty file, or a file with the right size and only zeros.
	// An MP3 may have zeros in front of the sound.
	if zeros := bytes.Count(head, []byte{0}); zeros == len(head) && (zeros == 0 || f.Name != "MP3") {
		return Differs
	}

	return f.check(head)
}
