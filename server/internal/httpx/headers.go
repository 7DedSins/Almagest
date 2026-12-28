package httpx

import "net/http"

// "nosniff" and the other security headers go on every answer, including a 404 and /healthz.
// A page handler can replace the policy afterwards.
func SecureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := w.Header()
		// "nosniff" stops the browser from guessing that a text file is a script.
		headers.Set("X-Content-Type-Options", "nosniff")
		// "no-referrer" keeps the address of this page from other sites.
		headers.Set("Referrer-Policy", "no-referrer")
		// "same-origin" stops other sites from keeping access to this window through an opener.
		headers.Set("Cross-Origin-Opener-Policy", "same-origin")
		// "camera=()" and the other empty lists stop pages from using those browser features.
		headers.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		// "'none'" blocks loads, base URLs, forms, and framing until a page sets its own policy.
		headers.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		// Strict-Transport-Security would lock out people who use plain http:// at home.
		next.ServeHTTP(w, r)
	})
}
