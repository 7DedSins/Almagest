// Package bookfile is the safe way into a book. Strangers made these files, and they often lie on a slow cloud drive. So it asks the storage as
// rarely as possible, and it refuses files that are broken or made to fill the memory. It never blames a book for a mistake of the storage.
package bookfile

import "time"

// Limits is the only table of limits for opening books. Every format that Almagest learns to read adds its limits here.
type Limits struct {
	Read   int64         // Bytes that may be read from the storage for one book.
	Time   time.Duration // From Open until the last read.
	Block  int           // Bytes in one question to the storage. The last block of a file can be almost twice as long.
	Blocks int           // Blocks that are remembered. 16 blocks of 64 KB are about 1 MB of memory for each open book.

	// These are for ZIP files. An EPUB is one.
	Entries   int   // Parts in one ZIP, folders included.
	Directory int64 // Bytes for the table of contents, the search for it included.
	Unpacked  int64 // All parts together after unpacking.
	Part      int64 // One part after unpacking.
	Ratio     int64 // 200 means: unpacked, a part may be 200 times as large as packed.
	RatioFrom int64 // Smaller parts are not checked for Ratio. A short text with many spaces also packs very well.

	// These are for the XML texts and the metadata of a book.
	XML    int64 // Bytes in one XML text.
	Depth  int   // Tags inside each other.
	Tokens int   // Pieces of one XML text.
	Items  int   // Authors, identifiers or subjects, counted separately.
	Line   int   // Runes in a title or a name.
	Text   int   // Runes in a description.

	// These are for pictures.
	Picture int64 // Bytes in one picture file.
	// Some pictures need 12 bytes of memory per pixel while they are read, and the strict compose file gives Almagest 512 MB.
	Pixels      int           // Width times height.
	PictureTime time.Duration // Time to read a picture. A file of a few MB can ask for hours of work.

	// These are for PDF files.
	Steps     int   // Pieces that are looked up in one PDF. A piece can lead to another one, and in a hostile file they lead in a circle.
	Nesting   int   // Lists inside each other in one piece.
	Piece     int   // Bytes of one piece.
	Tables    int   // Each change of a PDF adds one.
	TableSize int64 // Bytes of all compressed tables together after unpacking.
	PackSize  int64 // Bytes of one pack of pieces after unpacking.
}

// DefaultLimits gives the limits for real books. Tests use smaller ones.
func DefaultLimits() Limits {
	return Limits{
		// 64 << 20 is 64 times 1,048,576 bytes, so 64 MB. << 10 stands for KB, and << 30 for GB.
		Read:   64 << 20,
		Time:   2 * time.Minute,
		Block:  64 << 10,
		Blocks: 16,

		Entries:   20_000,
		Directory: 4 << 20,
		Unpacked:  2 << 30,
		Part:      256 << 20,
		Ratio:     200,
		RatioFrom: 1 << 20,

		XML:    2 << 20,
		Depth:  100,
		Tokens: 100_000,
		Items:  100,
		Line:   1000,
		Text:   20_000,

		Picture:     16 << 20,
		Pixels:      16_000_000,
		PictureTime: 20 * time.Second,

		Steps:     100,
		Nesting:   50,
		Piece:     64 << 10,
		Tables:    50,
		TableSize: 16 << 20,
		PackSize:  8 << 20,
	}
}
