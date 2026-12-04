package sse

import "net/http"

// RequestHeaders returns the protocol headers used by future upstream SSE calls.
func RequestHeaders() http.Header {
	headers := make(http.Header)
	headers.Set("Accept", "text/event-stream")
	headers.Set("Cache-Control", "no-cache")
	return headers
}
