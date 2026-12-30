package meta

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"
)

// cleanLine makes one clean line: " A\n\tLong   Title " gives "A Long Title". It has at most limit letters. Invisible signs are left out. One of them turns the
// rest of a line around, and a stranger could use it to make a title look like something else.
func cleanLine(text string, limit int) string {
	var line strings.Builder
	space := false

	for _, char := range text {
		// Cf is the group of invisible signs. These two of them join and separate letters, and Persian and Hindi cannot be written without them.
		if unicode.Is(unicode.Cf, char) && char != '\u200c' && char != '\u200d' {
			continue
		}

		if unicode.IsSpace(char) || unicode.IsControl(char) {
			space = line.Len() != 0
			continue
		}

		if space {
			limit--
		}

		if limit <= 0 {
			break
		}

		if space {
			line.WriteByte(' ')
			space = false
		}

		line.WriteRune(char)
		limit--
	}

	return line.String()
}

// plainText makes plain text from a description, which often has web code in it: "<p>One</p><p>Two &amp; three</p>" gives "One\nTwo & three".
// It has at most limit letters.
func plainText(text string, limit int) string {
	var out strings.Builder
	lines := strings.SplitSeq(html.UnescapeString(stripTags(text)), "\n")

	for raw := range lines {
		room := limit

		if out.Len() != 0 {
			room--
		}

		line := cleanLine(raw, room)

		if line == "" {
			continue
		}

		if out.Len() != 0 {
			out.WriteByte('\n')
			limit--
		}

		out.WriteString(line)
		limit -= utf8.RuneCountInString(line)

		if limit <= 1 {
			break
		}
	}

	return out.String()
}

// stripTags leaves out tags such as <b>, and everything between <script> and </script>. It goes through the text once. A hostile text with a million "<"
// must not be searched a million times.
func stripTags(text string) string {
	var out strings.Builder
	var hidden string

	for i := 0; i < len(text); {
		// hidden is "script" or "style" while we are between its two tags.
		if hidden != "" {
			if text[i] != '<' || !closesTag(text[i:], hidden) {
				i++
				continue
			}
		}

		if text[i] != '<' || !startsTag(text[i+1:]) {
			out.WriteByte(text[i])
			i++
			continue
		}

		end := strings.IndexByte(text[i+1:], '>')

		if end < 0 {
			// With no > left, the rest is ordinary text unless it is inside script or style.
			if hidden == "" {
				out.WriteString(text[i:])
			}

			break
		}

		end += i + 1
		hidden = ""
		tag := text[i+1 : end]
		name, closing := strings.CutPrefix(tag, "/")
		name = strings.ToLower(name[:tagNameEnd(name)])

		switch name {
		case "p", "br", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6", "tr":
			out.WriteByte('\n')
		case "script", "style":
			if !closing && !strings.HasSuffix(strings.TrimSpace(tag), "/") {
				hidden = name
			}
		}

		i = end + 1
	}

	return out.String()
}

// startsTag tells whether a tag begins, given the text after "<". In "a < b" there is a space, so that is no tag.
func startsTag(text string) bool {
	char, _ := utf8.DecodeRuneInString(text)
	return unicode.IsLetter(char) || char == '/' || char == '!' || char == '?'
}

// tagNameEnd gives the end of a tag name, before a space or a slash.
func tagNameEnd(tag string) int {
	for i, char := range tag {
		if unicode.IsSpace(char) || char == '/' {
			return i
		}
	}

	return len(tag)
}

// closesTag recognizes </script and </style even when their contents have stray < signs.
func closesTag(text, name string) bool {
	end := 2 + len(name)

	if len(text) <= end || !strings.HasPrefix(text, "</") || !strings.EqualFold(text[2:end], name) {
		return false
	}

	char, _ := utf8.DecodeRuneInString(text[end:])
	return char == '>' || char == '/' || unicode.IsSpace(char)
}

// sortTitle gives the title for sorting: "The Hobbit" stands under H as "Hobbit, The". Only in English, because "die" is an article in German and a word
// in English. Books that name no language are taken as English.
func sortTitle(title, language string) string {
	if language != "" && language != "en" && !strings.HasPrefix(language, "en-") {
		return title
	}

	article, rest, _ := strings.Cut(title, " ")

	hasWord := strings.ContainsFunc(rest, func(char rune) bool {
		return unicode.IsLetter(char) || unicode.IsDigit(char)
	})

	if hasWord {
		switch strings.ToLower(article) {
		case "a", "an", "the":
			return rest + ", " + article
		}
	}

	return title
}

// isbn gives "9780441172719" for "978-0-441-17271-9", and "" when it is no ISBN. The last digit is calculated from the others, so a typing mistake shows.
func isbn(text string) string {
	digits := strings.Map(func(char rune) rune {
		if char == '-' || unicode.IsSpace(char) {
			return -1
		}

		return unicode.ToUpper(char)
	}, text)

	// Every product in a shop has a number of 13 digits. Only those with 978 or 979 in front are books.
	book := strings.HasPrefix(digits, "978") || strings.HasPrefix(digits, "979")

	if len(digits) != 10 && (len(digits) != 13 || !book) {
		return ""
	}

	sum := 0

	for i, digit := range []byte(digits) {
		value := int(digit) - '0'

		if digit == 'X' && len(digits) == 10 && i == 9 {
			value = 10
		} else if value < 0 || value > 9 {
			return ""
		}

		if len(digits) == 10 {
			// The first digit counts 10 times, the second 9 times, and the last once. The sum must be divisible by 11. X stands for 10.
			sum += (10 - i) * value
		} else {
			// The digits count once and three times in turn. The sum must be divisible by 10.
			sum += (1 + 2*(i%2)) * value
		}
	}

	if (len(digits) == 10 && sum%11 == 0) || (len(digits) == 13 && sum%10 == 0) {
		return digits
	}

	return ""
}
