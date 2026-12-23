package render

import (
	"bytes"
	"errors"
)

const maxAppendixHTML = 512 << 10

// ErrAppendixHTMLLimit identifies a refused opt-in Deck before output.
var ErrAppendixHTMLLimit = errors.New("Deck with dependency appendix exceeds 512 KiB")

type appendixHTML struct{ buf bytes.Buffer }

func (h *appendixHTML) Write(p []byte) (int, error) {
	if len(p) > maxAppendixHTML-h.buf.Len() {
		return 0, ErrAppendixHTMLLimit
	}
	return h.buf.Write(p)
}

func peerStatus(optional *bool) string {
	if optional == nil {
		return "Requirement unknown"
	}
	if *optional {
		return "Optional"
	}
	return "Required"
}
