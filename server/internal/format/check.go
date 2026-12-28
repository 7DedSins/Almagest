package format

import "bytes"

// This file looks at the first bytes of a file. Most formats begin with a mark: a PDF starts with "%PDF-",
// whatever the file is called. A mark is a function that answers "is it there?", and a rule turns marks into a Result.
//
// Differs is said only when it is certain. A wrong Differs would keep people from opening a good book.

// starts makes a mark: starts(60, "BOOKMOBI") is true for a file with BOOKMOBI at byte 60, counted from 0.
func starts(offset int, text string) func([]byte) bool {
	return func(head []byte) bool {
		// A short head has no byte 60. Without the length check, head[60:] would crash the program.
		return len(head) >= offset+len(text) && string(head[offset:offset+len(text)]) == text
	}
}

// within reports whether text stands anywhere in the first limit bytes. Capitals do not matter, and text is in lower case.
func within(head []byte, limit int, text string) bool {
	return bytes.Contains(bytes.ToLower(head[:min(limit, len(head))]), []byte(text))
}

// These marks are used by several rules. An MP4 file has its own length first, so the mark "ftyp" stands at byte 4.
var (
	zip  = starts(0, "PK\x03\x04") // EPUB, DOCX, ODT and zipped FB2 are all ZIP files with another ending.
	flac = starts(0, "fLaC")
	ogg  = starts(0, "OggS")
	wma  = starts(0, "\x30\x26\xb2\x75")
	aax  = starts(4, "ftypaax ") // A protected book from Audible.
	id3  = starts(0, "ID3")      // Title and author in front of the sound, mostly in MP3 files.
	mobi = starts(60, "BOOKMOBI")
	rtf  = starts(0, `{\rtf`)
	lit  = starts(0, "ITOLITLS")
	djvu = starts(0, "AT&TFORM")
)

// pdf allows rubbish before the mark, as PDF readers do, but only in the first 1024 bytes.
func pdf(head []byte) bool {
	return within(head, 1024, "%pdf-")
}

// palm is a book for old Palm devices. MOBI grew out of that format.
func palm(head []byte) bool {
	return mobi(head) || starts(60, "TEXtREAd")(head)
}

// mp4 also needs byte 0 to be zero. A text that begins with "The ftyp" has the same four letters at byte 4.
func mp4(head []byte) bool {
	return starts(0, "\x00")(head) && starts(4, "ftyp")(head)
}

// mp3 is true for an ID3 block or for the first two bytes of a piece of MP3 sound, for example FF FB.
// The first 11 bits are 1. The two bits 01 near the end mean "layer 3", the 3 in MP3.
func mp3(head []byte) bool {
	return id3(head) || len(head) >= 2 && head[0] == 0xff && head[1]&0xe0 == 0xe0 && head[1]>>1&3 == 1
}

func webPage(head []byte) bool {
	return within(head, 1024, "<!doctype html") || within(head, 1024, "<html")
}

func fictionBook(head []byte) bool {
	return within(head, HeadSize, "<fictionbook")
}

// fb2Name is true when the first file in the ZIP has a name such as "book.fb2". A ZIP file begins with that name.
func fb2Name(head []byte) bool {
	return within(head, 256, ".fb2")
}

// mimetype makes a mark for EPUB and ODT. Their first file in the ZIP is called "mimetype" and holds the type as plain text.
func mimetype(text string) func([]byte) bool {
	return func(head []byte) bool {
		return starts(30, "mimetype")(head) && within(head, 128, text)
	}
}

// noMark is for formats without a mark that a reliable public description names.
func noMark([]byte) bool {
	return false
}

// foreign is true when the file certainly is another format than a text or an unknown one.
// "%PDF-" counts only at byte 0 here, because a text may write about it.
func foreign(head []byte) bool {
	for _, mark := range []func([]byte) bool{zip, starts(0, "%PDF-"), palm, rtf, lit, djvu, flac, ogg, wma, mp4} {
		if mark(head) {
			return true
		}
	}

	return false
}

// mustHave is the rule for formats that always have their mark. An "RTF" without {\rtf is not RTF.
func mustHave(mark func([]byte) bool) func([]byte) Result {
	return func(head []byte) Result {
		if mark(head) {
			return Matches
		}

		return Differs
	}
}

// mayHave is the rule for formats that can also start in another way. Some MP3 files begin with rubbish and still play.
// Only a file that certainly is something else gives Differs, for example a web page with an error that was saved as x.mp3.
func mayHave(mark func([]byte) bool) func([]byte) Result {
	return func(head []byte) Result {
		if mark(head) {
			return Matches
		}

		if foreign(head) || webPage(head) {
			return Differs
		}

		return Unsure
	}
}

// insideZip is the rule for formats that are ZIP files. Without the mark it may still be the right format:
// only looking inside the ZIP can tell, and that needs more than the first bytes.
func insideZip(mark func([]byte) bool) func([]byte) Result {
	return func(head []byte) Result {
		if !zip(head) {
			return Differs
		}

		if mark(head) {
			return Matches
		}

		return Unsure
	}
}

// afterID3 is the rule for FLAC and Ogg. Some programs put an ID3 block in front, which hides the mark.
func afterID3(mark func([]byte) bool) func([]byte) Result {
	return func(head []byte) Result {
		if mark(head) {
			return Matches
		}

		if id3(head) {
			return Unsure
		}

		return Differs
	}
}

// checkText is for TXT and Markdown, which are just letters. A web page is a text too, so it is not refused.
func checkText(head []byte) Result {
	if foreign(head) {
		return Differs
	}

	return Unsure
}

// checkKFX does not refuse a ZIP. No reliable public description says that a KFX file is never one.
func checkKFX(head []byte) Result {
	if zip(head) {
		return Unsure
	}

	return mayHave(noMark)(head)
}

// checkMP4 is for M4B and M4A. A protected Audible file with that ending cannot be played.
func checkMP4(head []byte) Result {
	if aax(head) || id3(head) {
		return Differs
	}

	return mayHave(mp4)(head)
}

// checkOpus is for Opus, which is stored inside an Ogg file. The first packet, at byte 28, says what is inside.
func checkOpus(head []byte) Result {
	if ogg(head) && !starts(28, "OpusHead")(head) {
		return Unsure
	}

	return afterID3(ogg)(head)
}

func checkAAX(head []byte) Result {
	if mp4(head) && !aax(head) {
		return Unsure
	}

	return mustHave(mp4)(head)
}
