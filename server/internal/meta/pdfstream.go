package meta

// This file reads streams: pieces that carry many bytes, mostly compressed. Newer PDF programs put the table itself into one, and pack many small pieces
// together into another. That makes a file smaller, but nothing in it can be read without unpacking.

import (
	"bytes"
	"compress/zlib"
	"io"
)

// stream gives the unpacked bytes of a stream. dict is its dictionary, and place is right behind it:
//
//	<< /Length 49 /Filter /FlateDecode >>
//	stream
//	...49 bytes...
//	endstream
func (r *pdfReader) stream(dict pdfDict, place, limit int64) ([]byte, bool) {
	data, ok := r.unpackStream(dict, place, limit)

	if !ok {
		return nil, false
	}

	return r.streamPrediction(dict, data)
}

// unpackStream reads Length bytes after the stream's line ending. FlateDecode can expand them, so the limit applies both times.
func (r *pdfReader) unpackStream(dict pdfDict, place, limit int64) ([]byte, bool) {
	length, ok := r.resolve(dict["Length"]).(int64)

	if !ok || length < 0 || length > limit {
		return nil, false
	}

	filter, filtered := dict["Filter"]

	if filtered {
		name, ok := r.streamParameter(filter).(pdfName)

		if !ok || name != "FlateDecode" {
			return nil, false
		}
	}

	p := r.parserAt(place, 64)

	if p.word() != "stream" {
		return nil, false
	}

	start := p.place()

	// The word ends with CR LF or LF. A few programs write only CR.
	switch {
	case bytes.HasPrefix(p.data, []byte("\r\n")):
		start += 2
	case bytes.HasPrefix(p.data, []byte("\n")), bytes.HasPrefix(p.data, []byte("\r")):
		start++
	default:
		return nil, false
	}

	// parserAt stops at the end of the file. When the length is wrong and too large, zlib still knows where its data end.
	data := r.parserAt(start, int(length)).data

	if !filtered {
		return data, true
	}

	reader, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}

	defer reader.Close()

	// A few KB can unpack to gigabytes, so reading stops at the limit. What was read until there can still be used. An error is ignored on purpose: many
	// programs write a wrong checksum or forget the last bytes, and every other reader takes what came before it.
	data, _ = io.ReadAll(io.LimitReader(reader, limit))
	return data, true
}

// streamParameter unwraps a name or dictionary that may stand in a one-item list. Both the list and its item may be references.
func (r *pdfReader) streamParameter(value any) any {
	value = r.resolve(value)

	if list, ok := value.([]any); ok && len(list) == 1 {
		return r.resolve(list[0])
	}

	return value
}

// streamInt gives the default when a key is missing. A key with a bad value or a missing reference fails instead.
func (r *pdfReader) streamInt(dict pdfDict, key string, fallback int64) (int64, bool) {
	value, exists := dict[key]

	if !exists {
		return fallback, true
	}

	n, ok := r.resolve(value).(int64)
	return n, ok
}

// streamPrediction undoes a trick that makes tables smaller. The lines of a table are almost equal, so programs save only the difference from the line above.
// The rules come from the picture format PNG, where the same trick is used for lines of pixels.
func (r *pdfReader) streamPrediction(dict pdfDict, data []byte) ([]byte, bool) {
	value := r.streamParameter(dict["DecodeParms"])

	// No parameters, or the list [null], which means the same.
	if value == nil {
		return data, true
	}

	params, ok := value.(pdfDict)

	if !ok {
		return nil, false
	}

	predictor, ok := r.streamInt(params, "Predictor", 1)

	if !ok {
		return nil, false
	}

	if predictor == 1 {
		return data, true
	}

	if predictor < 10 || predictor > 15 {
		return nil, false
	}

	columns, columnsOK := r.streamInt(params, "Columns", 1)
	colors, colorsOK := r.streamInt(params, "Colors", 1)
	bits, bitsOK := r.streamInt(params, "BitsPerComponent", 8)

	if !columnsOK || columns < 1 || !colorsOK || colors != 1 || !bitsOK || bits != 8 {
		return nil, false
	}

	return pdfPNG(data, int(columns))
}

// pdfPNG restores the rows. In front of each row stands one byte that says how its bytes were predicted. The result is shorter than data, so it can be
// written into the same memory without touching what is not read yet.
func pdfPNG(data []byte, columns int) ([]byte, bool) {
	width := columns + 1
	written := 0

	for start := 0; start <= len(data)-width; start += width {
		filter := data[start]

		if filter > 4 {
			return nil, false
		}

		for column, digit := range data[start+1 : start+width] {
			var left, up, corner byte

			if column > 0 {
				left = data[written-1]
			}

			if written >= columns {
				up = data[written-columns]

				if column > 0 {
					corner = data[written-columns-1]
				}
			}

			switch filter {
			case 1:
				digit += left
			case 2:
				digit += up
			case 3:
				digit += byte((int(left) + int(up)) / 2)
			case 4:
				digit += pdfPaeth(left, up, corner)
			}

			data[written] = digit
			written++
		}
	}

	return data[:written], true
}

// pdfPaeth is the fourth kind of prediction, named after its inventor. It takes the neighbour that is closest to left + up - corner.
func pdfPaeth(left, up, corner byte) byte {
	guess := int(left) + int(up) - int(corner)
	leftGap := pdfDistance(guess, int(left))
	upGap := pdfDistance(guess, int(up))
	cornerGap := pdfDistance(guess, int(corner))

	if leftGap <= upGap && leftGap <= cornerGap {
		return left
	}

	if upGap <= cornerGap {
		return up
	}

	return corner
}

// pdfDistance counts the steps between two numbers in either order.
func pdfDistance(a, b int) int {
	return max(a-b, b-a)
}

// streamTable reads a compressed table. Its dictionary serves as the trailer as well.
func (r *pdfReader) streamTable(place int64) (pdfTable, bool) {
	value, end, ok := r.pieceAt(place, -1)
	dict, isDict := value.(pdfDict)

	if !ok || !isDict {
		return pdfTable{}, false
	}

	widths, width, ok := streamWidths(dict)

	if !ok {
		return pdfTable{}, false
	}

	index, ok := streamIndex(dict)

	if !ok || len(index)/2 > r.limits.Tokens-r.sections {
		return pdfTable{}, false
	}

	data, ok := r.unpackStream(dict, end, r.limits.TableSize-r.tableBytes)

	if !ok {
		return pdfTable{}, false
	}

	// The filter bytes and any incomplete row also took space when the table was unpacked.
	r.tableBytes += int64(len(data))
	data, ok = r.streamPrediction(dict, data)

	if !ok {
		return pdfTable{}, false
	}

	table := pdfTable{trailer: dict}

	for i := 0; i < len(index); i += 2 {
		first, firstOK := index[i].(int64)
		count, countOK := index[i+1].(int64)

		if !firstOK || !countOK || first < 0 || count < 0 {
			return pdfTable{}, false
		}

		// Count only complete lines before multiplying by the width, so even a huge count cannot overflow.
		count = min(count, int64(len(data))/width)
		size := count * width
		table.sections = append(table.sections, pdfSection{
			first: first, count: count, width: width, lines: data[:size], widths: widths,
		})
		data = data[size:]
	}

	r.sections += len(table.sections)
	return table, true
}

// streamWidths gives three widths and their sum. A zero-width number takes up no bytes.
func streamWidths(dict pdfDict) ([3]int, int64, bool) {
	var widths [3]int
	var width int64
	values, ok := dict["W"].([]any)

	if !ok || len(values) != len(widths) {
		return widths, 0, false
	}

	for i, value := range values {
		n, ok := value.(int64)

		if !ok || n < 0 || n > 8 {
			return widths, 0, false
		}

		widths[i] = int(n)
		width += n
	}

	return widths, width, width > 0
}

// streamIndex gives the section pairs. Without Index, the only section starts at piece zero and has Size lines.
func streamIndex(dict pdfDict) ([]any, bool) {
	value, exists := dict["Index"]

	if !exists {
		return []any{int64(0), dict["Size"]}, true
	}

	index, ok := value.([]any)
	return index, ok && len(index)%2 == 0
}

// pdfPack holds one unpacked object stream. The number and offset pairs take up the first bytes before the values.
type pdfPack struct {
	number int64
	count  int64
	first  int64
	data   []byte
}

// packed gives one piece from a pack. The last pack stays unpacked, because the catalog and the page tree are mostly in the same one.
func (r *pdfReader) packed(pack, number int64) (any, bool) {
	cached := r.lastPack

	if cached == nil || cached.number != pack {
		var ok bool
		cached, ok = r.loadPack(pack)

		if !ok {
			return nil, false
		}

		r.lastPack = cached
	}

	// "1 0 2 17" at the start of the pack means: piece 1 begins at 0, and piece 2 at 17, counted from first.
	header := pdfParser{data: cached.data[:cached.first]}
	values := cached.data[cached.first:]

	for range cached.count {
		id, idOK := header.integer()
		offset, offsetOK := header.integer()

		if !idOK || !offsetOK {
			return nil, false
		}

		if id != number {
			continue
		}

		if offset < 0 || offset >= int64(len(values)) {
			return nil, false
		}

		p := pdfParser{data: values[offset:], nesting: r.limits.Nesting}
		return p.value()
	}

	return nil, false
}

// loadPack looks up the pack as one piece. A pack has a stream of its own, so it must have a byte place.
func (r *pdfReader) loadPack(pack int64) (*pdfPack, bool) {
	place, packed, ok := r.piecePlace(pack)

	if !ok || packed {
		return nil, false
	}

	value, end, ok := r.pieceAt(place, pack)
	dict, isDict := value.(pdfDict)

	if !ok || !isDict {
		return nil, false
	}

	// Without these two numbers, both are 0, and nothing is found in the pack.
	count, _ := dict["N"].(int64)
	first, _ := dict["First"].(int64)
	data, ok := r.stream(dict, end, r.limits.PackSize)

	if !ok || first < 0 || first > int64(len(data)) {
		return nil, false
	}

	return &pdfPack{number: pack, count: count, first: first, data: data}, true
}
