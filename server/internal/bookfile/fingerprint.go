package bookfile

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

// These numbers are part of every saved fingerprint. With other ones, no saved fingerprint would fit any more.
const (
	quickHashPartSize = 65_536  // The first and the last 64 KB.
	quickHashFullSize = 131_072 // Up to 128 KB, the whole file.
)

// QuickHash gives a fingerprint of the file, for example "9f86d08...", without reading all of it: the SHA-256 of its size and its two ends. It finds a file
// that was renamed. The end of an EPUB has a checksum of every part of the book, so another book does not get the same one.
// An empty file gives "", because all empty files are equal.
func (f *File) QuickHash() (string, error) {
	size := f.Size()

	if size == 0 {
		return "", nil
	}

	hash := sha256.New()
	// The size as 8 bytes, the largest digit first. 300 is 00 00 00 00 00 00 01 2C.
	var sizeBytes [8]byte
	binary.BigEndian.PutUint64(sizeBytes[:], uint64(size))
	hash.Write(sizeBytes[:])

	length := size

	if size > quickHashFullSize {
		length = quickHashPartSize
	}

	part := make([]byte, length)

	if _, err := f.ReadAt(part, 0); err != nil {
		return "", err
	}

	hash.Write(part)

	if size > quickHashFullSize {
		if _, err := f.ReadAt(part, size-quickHashPartSize); err != nil {
			return "", err
		}

		hash.Write(part)
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}
