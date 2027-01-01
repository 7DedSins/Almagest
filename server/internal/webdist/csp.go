package webdist

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"slices"
	"strings"
)

// <script type="module"> is the kind of script tag our own build writes.
var scriptTags = regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)

// "script-src 'self'" lets the page load script files from our server.
// A Content-Security-Policy lists what a page may load. The browser enforces it.
// If a stranger adds an inline script, it only runs if its fingerprint is on the list.
func pagePolicy(pages ...[]byte) string {
	parts := []string{
		// "'none'" blocks loads unless a rule below allows them.
		"default-src 'none'",
		// "'self'" allows our script files. Only the listed hashes allow inline scripts.
		strings.Join(append([]string{"script-src 'self'"}, inlineScriptHashes(pages)...), " "),
		// "'self'" allows our style sheets. Inline <style> blocks stay blocked.
		"style-src 'self'",
		// "'unsafe-inline'" here allows the style attributes SvelteKit puts on two elements.
		"style-src-attr 'unsafe-inline'",
		// "data:" allows the icon written inside the page.
		"img-src 'self' data:",
		// "'self'" keeps fonts on our server.
		"font-src 'self'",
		// "'self'" keeps requests from scripts on our server.
		"connect-src 'self'",
		// "'self'" keeps audio and video on our server.
		"media-src 'self'",
		// "'self'" lets our pages frame content from our server.
		"frame-src 'self'",
		// "'self'" keeps worker scripts on our server.
		"worker-src 'self'",
		// "'self'" keeps the app manifest on our server.
		"manifest-src 'self'",
		// "'none'" stops a <base> tag from changing where relative links point.
		"base-uri 'none'",
		// "'self'" keeps form submissions on our server.
		"form-action 'self'",
		// "'none'" stops other sites from showing Almagest inside their pages.
		"frame-ancestors 'none'",
	}

	return strings.Join(parts, "; ")
}

func readerPolicy(pages ...[]byte) string {
	parts := []string{
		"default-src 'none'",
		strings.Join(append([]string{"script-src 'self'"}, inlineScriptHashes(pages)...), " "),
		// "'unsafe-inline' blob:" allows styles inside the book.
		"style-src 'self' 'unsafe-inline' blob:",
		"style-src-attr 'unsafe-inline'",
		// "data: blob:" allows the book's pictures. Without 'self', a picture cannot request anything from this server.
		"img-src data: blob:",
		// "data: blob:" allows fonts made from the book.
		"font-src 'self' data: blob:",
		"connect-src 'self'",
		// "'none'" keeps media out of the book.
		"media-src 'none'",
		// "blob:" allows frames our page made from the book.
		"frame-src blob:",
		"worker-src 'self'",
		"manifest-src 'self'",
		"base-uri 'none'",
		// "'none'" prevents the book from submitting a form.
		"form-action 'none'",
		// "'self'" allows the book frame. WebKit passes this policy on and would refuse the frame with 'none'.
		"frame-ancestors 'self'",
	}

	return strings.Join(parts, "; ")
}

// <script>start()</script> gives 'sha256-...', a fingerprint of exactly the text start().
// Change one letter and the fingerprint changes. The browser refuses the changed script.
func inlineScriptHashes(pages [][]byte) []string {
	var hashes []string

	for _, page := range pages {
		for _, script := range scriptTags.FindAllSubmatch(page, -1) {
			if strings.Contains(string(script[1]), " src=") {
				continue
			}

			// "\r\n" becomes "\n", just as when a browser reads HTML.
			body := strings.ReplaceAll(string(script[2]), "\r\n", "\n")
			sum := sha256.Sum256([]byte(body))
			hash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"

			if !slices.Contains(hashes, hash) {
				hashes = append(hashes, hash)
			}
		}
	}

	return hashes
}
