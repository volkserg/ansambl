package ansi

import (
	"fmt"
	"strconv"
	"strings"
)

// Span is a text segment paired with space-separated CSS classes.
type Span struct {
	Text string `json:"text"`
	Cls  string `json:"cls,omitempty"`
}

// Parser converts ANSI SGR sequences into Catppuccin CSS class spans
// while preserving style state across lines.
type Parser struct {
	fg        int // -1 unset, 0..15
	bg        int // -1 unset, 0..15
	bold      bool
	dim       bool
	italic    bool
	underline bool
}

// NewParser returns a stateful ANSI SGR parser.
func NewParser() *Parser {
	return &Parser{fg: -1, bg: -1}
}

// ParseLine parses a single line with a fresh parser.
func ParseLine(line string) []Span {
	return NewParser().Parse(line)
}

// Strip removes ANSI escape sequences and carriage returns for plain-text parsing.
func Strip(line string) string {
	spans := ParseLine(line)
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// Parse converts line into spans and updates the parser's active SGR state.
func (p *Parser) Parse(line string) []Span {
	line = strings.ReplaceAll(line, "\r", "")
	if line == "" {
		return []Span{}
	}

	var spans []Span
	var buf strings.Builder

	flush := func() {
		if buf.Len() == 0 {
			return
		}
		cls := p.classes()
		text := buf.String()
		buf.Reset()
		if len(spans) > 0 && spans[len(spans)-1].Cls == cls {
			spans[len(spans)-1].Text += text
			return
		}
		spans = append(spans, Span{Text: text, Cls: cls})
	}

	n := len(line)
	for i := 0; i < n; {
		if line[i] != 0x1b {
			buf.WriteByte(line[i])
			i++
			continue
		}

		if i+1 >= n {
			i++
			continue
		}

		next := line[i+1]
		switch next {
		case '[':
			// CSI sequence: ESC [ <params> <final byte 0x40..0x7E>
			j := i + 2
			for j < n && !(line[j] >= 0x40 && line[j] <= 0x7e) {
				j++
			}
			if j >= n {
				// Truncated CSI sequence; drop it cleanly.
				i = n
				continue
			}
			finalByte := line[j]
			if finalByte == 'm' {
				flush()
				p.applySGR(line[i+2 : j])
			}
			i = j + 1
		case ']':
			// OSC sequence terminated by BEL (0x07) or ST (ESC \)
			j := i + 2
			for j < n {
				if line[j] == 0x07 {
					j++
					break
				}
				if line[j] == 0x1b && j+1 < n && line[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			i = j
		default:
			// Two-byte escape sequence; skip safely.
			i += 2
		}
	}

	flush()
	if spans == nil {
		return []Span{}
	}
	return spans
}

func (p *Parser) reset() {
	p.fg = -1
	p.bg = -1
	p.bold = false
	p.dim = false
	p.italic = false
	p.underline = false
}

func (p *Parser) applySGR(params string) {
	if params == "" {
		p.reset()
		return
	}

	parts := strings.Split(params, ";")
	codes := make([]int, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			codes = append(codes, 0)
			continue
		}
		v, err := strconv.Atoi(part)
		if err != nil {
			continue
		}
		codes = append(codes, v)
	}

	for i := 0; i < len(codes); i++ {
		c := codes[i]
		switch {
		case c == 0:
			p.reset()
		case c == 1:
			p.bold = true
		case c == 2:
			p.dim = true
		case c == 3:
			p.italic = true
		case c == 4:
			p.underline = true
		case c == 22:
			p.bold = false
			p.dim = false
		case c == 23:
			p.italic = false
		case c == 24:
			p.underline = false
		case c >= 30 && c <= 37:
			p.fg = c - 30
		case c == 39:
			p.fg = -1
		case c >= 40 && c <= 47:
			p.bg = c - 40
		case c == 49:
			p.bg = -1
		case c >= 90 && c <= 97:
			p.fg = c - 90 + 8
		case c >= 100 && c <= 107:
			p.bg = c - 100 + 8
		case c == 38 || c == 48:
			isFG := c == 38
			if i+2 < len(codes) && codes[i+1] == 5 {
				mapped := map256To16(codes[i+2])
				if isFG {
					p.fg = mapped
				} else {
					p.bg = mapped
				}
				i += 2
			} else if i+4 < len(codes) && codes[i+1] == 2 {
				mapped := mapRGBTo16(codes[i+2], codes[i+3], codes[i+4])
				if isFG {
					p.fg = mapped
				} else {
					p.bg = mapped
				}
				i += 4
			}
		}
	}
}

func (p *Parser) classes() string {
	var cls []string
	if p.fg >= 0 && p.fg <= 15 {
		cls = append(cls, fmt.Sprintf("ansi-fg-%d", p.fg))
	}
	if p.bg >= 0 && p.bg <= 15 {
		cls = append(cls, fmt.Sprintf("ansi-bg-%d", p.bg))
	}
	if p.bold {
		cls = append(cls, "ansi-bold")
	}
	if p.dim {
		cls = append(cls, "ansi-dim")
	}
	if p.italic {
		cls = append(cls, "ansi-italic")
	}
	if p.underline {
		cls = append(cls, "ansi-underline")
	}
	return strings.Join(cls, " ")
}

func map256To16(idx int) int {
	if idx < 0 {
		return 7
	}
	if idx < 16 {
		return idx
	}
	if idx >= 232 {
		if idx < 240 {
			return 0
		}
		if idx < 248 {
			return 8
		}
		return 15
	}
	c := idx - 16
	r := (c / 36) * 51
	g := ((c / 6) % 6) * 51
	b := (c % 6) * 51
	return mapRGBTo16(r, g, b)
}

func mapRGBTo16(r, g, b int) int {
	bright := r > 170 || g > 170 || b > 170
	rb := r > 110
	gb := g > 110
	bb := b > 110
	base := 0
	if rb {
		base |= 1
	}
	if gb {
		base |= 2
	}
	if bb {
		base |= 4
	}
	if bright {
		base += 8
	}
	return base
}
