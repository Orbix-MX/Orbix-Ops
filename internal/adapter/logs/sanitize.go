package logs

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxAgentMessageBytes is the longest message delivered to an agent, suffix included.
	MaxAgentMessageBytes = 4 << 10
	truncatedSuffix      = "…[truncated]"
)

// AgentText returns a log message as an agent may see it, not truncated: cleaned first, then
// redacted by registered value and by pattern.
func (m *Manager) AgentText(appID, message string) string {
	return RedactPatterns(m.Redact(appID, CleanText(message)))
}

// TruncateAgentMessage cuts text to MaxAgentMessageBytes on a rune boundary.
func TruncateAgentMessage(text string) string {
	if len(text) <= MaxAgentMessageBytes {
		return text
	}
	cut := MaxAgentMessageBytes - len(truncatedSuffix)
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + truncatedSuffix
}

// CleanText removes what can hide text from a human reviewer: terminal escape sequences, control
// characters (tab and newline stay) and invisible or bidirectional Unicode.
func CleanText(text string) string {
	if isPlainASCII(text) {
		return text
	}
	text = strings.ToValidUTF8(text, "\uFFFD")
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if n := escapeLen(text[i:], r, size); n > 0 {
			i += n
			continue
		}
		if !isHidden(r) {
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

func isPlainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x7f || (c < 0x20 && c != '\t' && c != '\n') {
			return false
		}
	}
	return true
}

// escapeLen returns the length of the terminal sequence at the start of s, or 0 if there is none.
// An unterminated sequence only loses its introducer, so it cannot swallow the rest of the line.
func escapeLen(s string, r rune, size int) int {
	kind := byte(0)
	body := size
	switch {
	case r == 0x1b:
		if len(s) < 2 {
			return size
		}
		kind = s[1]
		body = 2
	case r >= 0x80 && r <= 0x9f: // C1 form: U+009B is ESC [
		kind = byte(r) - 0x40
	default:
		return 0
	}

	switch kind {
	case '[': // CSI: parameters, intermediates, final byte
		i := body
		for i < len(s) && s[i] >= 0x20 && s[i] <= 0x3f {
			i++
		}
		if i < len(s) && s[i] >= 0x40 && s[i] <= 0x7e {
			return i + 1
		}
		return body
	case ']', 'P', 'X', '^', '_': // OSC, DCS, SOS, PM, APC: a string up to BEL or ST
		for i := body; i < len(s); i++ {
			switch {
			case s[i] == 0x07:
				return i + 1
			case s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\':
				return i + 2
			case strings.HasPrefix(s[i:], "\u009c"):
				return i + len("\u009c")
			}
		}
		return body
	}
	if r != 0x1b {
		return size
	}
	if kind >= 0x20 && kind <= 0x2f { // two or more characters, such as ESC ( B
		i := 1
		for i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f {
			i++
		}
		if i < len(s) && s[i] >= 0x30 && s[i] <= 0x7e {
			return i + 1
		}
		return size
	}
	if kind >= 0x30 && kind <= 0x7e {
		return 2
	}
	return size
}

// isHidden reports control characters and code points that render as nothing or reorder text.
func isHidden(r rune) bool {
	switch {
	case r == '\t' || r == '\n':
		return false
	case unicode.IsControl(r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r),
		unicode.Is(unicode.Co, r), unicode.Is(unicode.Variation_Selector, r),
		unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r), unicode.Is(unicode.Noncharacter_Code_Point, r):
		return true
	case r >= 0xE0000 && r <= 0xE0FFF: // tags and unassigned default-ignorable code points
		return true
	}
	return r == 0x2800 // blank braille pattern
}
