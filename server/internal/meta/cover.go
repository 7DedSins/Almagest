package meta

import (
	"encoding/xml"
	"errors"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
)

// coverItem is one manifest entry that may point to a cover or a page around it.
type coverItem struct {
	id, href, properties string
}

// epubCover tries the package's cover candidates in order and skips unreadable book parts.
func epubCover(z *bookfile.Zip, data []byte, part string, limits bookfile.Limits) ([]byte, error) {
	seen := make(map[string]bool)

	for _, href := range coverCandidates(data, part, limits) {
		name, ok := coverPart(z, part, href)

		if !ok || seen[name] {
			continue
		}

		seen[name] = true
		picture, err := readCoverPart(z, name, limits)

		if len(picture) != 0 || err != nil {
			return picture, err
		}

		if len(seen) == 6 {
			break
		}
	}

	return nil, nil
}

// coverCandidates collects the explicit choices first and the conventional names last.
func coverCandidates(data []byte, part string, limits bookfile.Limits) []string {
	var items []coverItem
	var stack []string
	var meta, guide string
	var hasGuide bool

	// A damaged end of the package does not erase the candidates seen before it.
	_ = walkXML(data, part, limits, func(token xml.Token) bool {
		switch tag := token.(type) {
		case xml.StartElement:
			var parent string

			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}

			stack = append(stack, tag.Name.Local)

			switch {
			case parent == "manifest" && tag.Name.Local == "item" && len(items) < limits.Entries:
				items = append(items, coverItem{id: attribute(tag, "id"), href: attribute(tag, "href"), properties: attribute(tag, "properties")})
			case tag.Name.Local == "meta" && meta == "" && attribute(tag, "name") == "cover":
				meta = attribute(tag, "content")
			case parent == "guide" && tag.Name.Local == "reference" && !hasGuide && strings.EqualFold(attribute(tag, "type"), "cover"):
				guide = attribute(tag, "href")
				hasGuide = true
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}

		return true
	})

	var candidates []string

	for _, item := range items {
		if slices.Contains(strings.Fields(item.properties), "cover-image") {
			candidates = append(candidates, item.href)
		}
	}

	if meta != "" {
		href := meta

		for _, item := range items {
			if item.id == meta {
				href = item.href
				break
			}
		}

		candidates = append(candidates, href)
	}

	candidates = append(candidates, guide)

	for _, item := range items {
		href, _, _ := strings.Cut(item.href, "#")
		base := path.Base(href)
		stem := strings.TrimSuffix(base, path.Ext(base))

		// This also takes a page called "cover.xhtml", because the picture on it is the cover.
		if coverName(item.id) || coverName(stem) {
			candidates = append(candidates, item.href)
		}
	}

	return candidates
}

// coverName recognizes the conventional names of otherwise unmarked cover images.
func coverName(name string) bool {
	switch strings.ToLower(name) {
	case "cover", "cover-image", "coverimage":
		return true
	}

	return false
}

// coverPart finds an address relative to the XML part, trying the literal spelling before unescaping it.
func coverPart(z *bookfile.Zip, part, href string) (string, bool) {
	href, _, _ = strings.Cut(strings.TrimSpace(href), "#")

	if href == "" {
		return "", false
	}

	dir := path.Dir(part)

	if name, ok := z.Find(path.Join(dir, href)); ok {
		return name, true
	}

	if unescaped, err := url.PathUnescape(href); err == nil && unescaped != href {
		return z.Find(path.Join(dir, unescaped))
	}

	return "", false
}

// readCoverPart accepts a picture directly or follows one image address from a cover page.
func readCoverPart(z *bookfile.Zip, name string, limits bookfile.Limits) ([]byte, error) {
	data, err := readCoverBytes(z, name, limits.Picture)

	if err != nil || data == nil {
		return nil, err
	}

	if bookfile.IsPicture(data) {
		return data, nil
	}

	switch strings.ToLower(path.Ext(name)) {
	case ".xhtml", ".html", ".htm", ".xml", ".svg":
	default:
		return nil, nil
	}

	if int64(len(data)) > limits.XML {
		return nil, nil
	}

	part, ok := coverPart(z, name, pageImage(data, name, limits))

	if !ok {
		return nil, nil
	}

	data, err = readCoverBytes(z, part, limits.Picture)

	if !bookfile.IsPicture(data) {
		return nil, err
	}

	return data, err
}

// readCoverBytes gives no bytes for a broken or protected part and returns storage errors.
func readCoverBytes(z *bookfile.Zip, part string, limit int64) ([]byte, error) {
	data, err := z.Read(part, limit)
	var bad *bookfile.BookError

	if errors.As(err, &bad) {
		return nil, nil
	}

	return data, err
}

// pageImage gives the first image address in a cover page. SVG's xlink:href has the local name href.
func pageImage(data []byte, part string, limits bookfile.Limits) string {
	var href string
	_ = walkXML(data, part, limits, func(token xml.Token) bool {
		tag, ok := token.(xml.StartElement)

		if !ok {
			return true
		}

		var address string

		switch tag.Name.Local {
		case "img":
			address = attribute(tag, "src")
		case "image":
			address = attribute(tag, "href")
		}

		address = strings.TrimSpace(address)

		if address == "" || strings.HasPrefix(strings.ToLower(address), "data:") {
			return true
		}

		href = address
		return false
	})

	return href
}
