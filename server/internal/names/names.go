// Package names cleans the names that readers and file listings provide.
package names

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/7DedSins/Almagest/server/internal/format"
)

var (
	website    = regexp.MustCompile(`(?i)^[\pL\pN-]+(?:\.[\pL\pN-]+)*\.(?:com|net|org|io|me|cc|to|info|xyz|site)$`)
	edgeWord   = regexp.MustCompile(`^\S+|\S+$`)
	bracketTag = regexp.MustCompile(`\s*\[([^\[\]]*)\]$`)
	tagWord    = regexp.MustCompile(`azw3|[\pL]+|[\pN]+`)
	numberWord = regexp.MustCompile(`(?i)(?:(?:^|[^\pL\pN])(?:volume|vol|book|part|tome|bk|v)|#)[\s.]*([0-9]+(?:\.[0-9]+)?)(?:$|[^\pL\pN])`)
	endNumber  = regexp.MustCompile(`(?:^|[^\pL\pN.\-])([0-9]{1,3}(?:\.[0-9]+)?)$`)
	// "King 2 - Ann One" gives 2. What stands behind the line is mostly the author.
	lineNumber = regexp.MustCompile(`(?:^|[^\pL\pN.\-])([0-9]{1,3}(?:\.[0-9]+)?) +- `)
	digits     = regexp.MustCompile(`[0-9]+`)
	kobo       = regexp.MustCompile(`(?i)[_ ]kobo$`)
)

func spaces(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func edges(text string) string {
	return strings.TrimFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || r == '-' || r == '_' || r == ','
	})
}

func underscores(text string) string {
	if !strings.ContainsFunc(text, unicode.IsSpace) {
		return strings.ReplaceAll(text, "_", " ")
	}

	return text
}

func unbracket(text string) string {
	for len(text) >= 2 {
		first, last := text[0], text[len(text)-1]

		if !(first == '<' && last == '>' || first == '[' && last == ']' || first == '(' && last == ')') {
			break
		}

		text = strings.TrimSpace(text[1 : len(text)-1])
	}

	return text
}

// Title cleans a supplied title and can take it from the file name.
func Title(raw, fileName string) string {
	text := strings.TrimSpace(raw)

	switch strings.ToLower(unbracket(text)) {
	case "", "unknown", "untitled", "title here", "no title":
		if fileName != "" {
			base := format.Title(fileName)

			if _, known := format.ByName(fileName); !known {
				base = strings.TrimSuffix(base, path.Ext(base))
			}

			text = strings.ReplaceAll(base, "_", " ")
		}
	}

	return cleanName(text, raw, false)
}

// Folder cleans a directory name, including trailing bracketed credits.
func Folder(raw string) string {
	return cleanName(raw, raw, true)
}

func cleanName(text, raw string, folder bool) string {
	text = spaces(underscores(strings.TrimSpace(text)))
	previous := text

	for {
		next := stripWebsite(text)
		next = kobo.ReplaceAllString(next, "")
		match := bracketTag.FindStringSubmatchIndex(next)

		if match != nil && (folder || knownTag(next[match[2]:match[3]])) {
			next = next[:match[0]]
		}

		next = edges(next)

		if next == "" {
			break
		}

		previous = next

		if next == text {
			break
		}

		text = next
	}

	if previous == "" {
		return raw
	}

	return previous
}

func stripWebsite(text string) string {
	return strings.TrimSpace(edgeWord.ReplaceAllStringFunc(text, func(word string) string {
		if website.MatchString(unbracket(edges(word))) {
			return ""
		}

		return word
	}))
}

func knownTag(text string) bool {
	for _, word := range tagWord.FindAllString(strings.ToLower(text), -1) {
		switch word {
		case "ln", "wn", "epub", "pdf", "kepub", "azw3", "mobi", "complete", "completed", "ongoing",
			"volume", "volumes", "vol", "v", "premium", "digital", "kobo", "retail":
			continue
		}

		if strings.ContainsFunc(word, func(r rune) bool { return !unicode.IsNumber(r) }) {
			return false
		}
	}

	return true
}

// Number reads an explicit volume number or a short number at the end.
func Number(text string) (float64, bool) {
	text = strings.TrimSpace(text)

	if _, known := format.ByName(text); known {
		text = format.Title(text)
	}

	text = strings.ReplaceAll(text, "_", " ")

	for {
		tag := bracketTag.FindStringIndex(text)

		if tag == nil {
			break
		}

		text = strings.TrimSpace(text[:tag[0]])
	}

	for _, pattern := range []*regexp.Regexp{numberWord, endNumber, lineNumber} {
		match := pattern.FindStringSubmatch(strings.TrimSpace(text))

		if match != nil {
			number, err := strconv.ParseFloat(match[1], 64)
			return number, err == nil
		}
	}

	return 0, false
}

// Person cleans a name and discards placeholders and ebook production credits.
func Person(raw string) string {
	name := edges(spaces(underscores(edges(raw))))
	check := strings.ToLower(unbracket(name))

	switch check {
	case "", "unknown", "unknown author", "n/a", "none", "author", "no author":
		return ""
	}

	for _, prefix := range []string{"epub created by", "epub made by", "ebook created by", "ebook made by"} {
		if strings.HasPrefix(check, prefix) {
			return ""
		}
	}

	if !strings.ContainsFunc(name, letterOrDigit) {
		return ""
	}

	return name
}

func letterOrDigit(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// PersonKey puts a single comma name in reading order and removes punctuation from the key.
func PersonKey(name string) string {
	if strings.Count(name, ",") == 1 {
		last, first, _ := strings.Cut(name, ",")
		name = first + " " + last
	}

	return spaces(strings.Map(func(r rune) rune {
		if letterOrDigit(r) {
			return unicode.ToLower(r)
		}

		return ' '
	}, name))
}

// Better prefers reading order and then mixed case.
func Better(a, b string) bool {
	aComma, bComma := strings.Contains(a, ","), strings.Contains(b, ",")

	if aComma != bComma {
		return !aComma
	}

	return mixedCase(a) && !mixedCase(b)
}

func mixedCase(name string) bool {
	return strings.ContainsFunc(name, unicode.IsUpper) && strings.ContainsFunc(name, unicode.IsLower)
}

// SortKey gives "Vol 000002" for "Vol 2", so lexical order follows volume order.
func SortKey(title string) string {
	return digits.ReplaceAllStringFunc(title, func(run string) string {
		if len(run) < 6 {
			return strings.Repeat("0", 6-len(run)) + run
		}

		return run
	})
}
