package viewer

import (
	"context"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

const Theme = "devlauncher-dark"

var theme = chroma.MustNewStyle(Theme, chroma.StyleEntries{
	chroma.Text:          "#E2E8EF",
	chroma.Keyword:       "#C792EA",
	chroma.KeywordType:   "#79BCCE",
	chroma.LiteralString: "#A6CE8C",
	chroma.LiteralNumber: "#E6C17A",
	chroma.Name:          "#C6D4DF",
	chroma.NameClass:     "#79BCCE",
	chroma.NameFunction:  "#82AAFF",
	chroma.Comment:       "#697583",
	chroma.Operator:      "#91B6D5",
})

var lightColors = map[chroma.Colour]chroma.Colour{
	chroma.MustParseColour("#C792EA"): chroma.MustParseColour("#6A3289"),
	chroma.MustParseColour("#79BCCE"): chroma.MustParseColour("#1D6370"),
	chroma.MustParseColour("#A6CE8C"): chroma.MustParseColour("#356527"),
	chroma.MustParseColour("#E6C17A"): chroma.MustParseColour("#805000"),
	chroma.MustParseColour("#C6D4DF"): chroma.MustParseColour("#293D4B"),
	chroma.MustParseColour("#82AAFF"): chroma.MustParseColour("#2456A0"),
	chroma.MustParseColour("#697583"): chroma.MustParseColour("#566575"),
	chroma.MustParseColour("#91B6D5"): chroma.MustParseColour("#355B79"),
}

type span struct {
	start, end uint32
	color      chroma.Colour
}

func highlight(ctx context.Context, name, source string, plain bool) (language string, spans []span) {
	language = "Plain text"
	defer func() {
		// Chroma iterators may panic when a lexer fails during tokenisation.
		if recover() != nil {
			spans = nil
		}
	}()
	lexer := lexers.Match(name)
	if lexer == nil {
		lexer = lexers.Analyse(source[:min(len(source), 4096)])
	}
	if lexer == nil || ctx.Err() != nil {
		return language, nil
	}
	language = lexer.Config().Name
	if plain {
		return language, nil
	}
	tokens, err := lexer.Tokenise(nil, source)
	if err != nil {
		return language, nil
	}
	defaultColor := theme.Get(chroma.Text).Colour
	offset := 0
	for tok := tokens(); tok != chroma.EOF; tok = tokens() {
		if ctx.Err() != nil {
			return language, nil
		}
		end := offset + len(tok.Value)
		// Some lexers synthesize a terminal newline. Clip it to the source.
		if offset >= len(source) {
			break
		}
		end = min(end, len(source))
		if source[offset:end] != tok.Value[:end-offset] {
			return language, nil
		}
		if color := theme.Get(tok.Type).Colour; color.IsSet() && color != defaultColor && end > offset {
			if n := len(spans); n > 0 && spans[n-1].end == uint32(offset) && spans[n-1].color == color {
				spans[n-1].end = uint32(end)
			} else {
				spans = append(spans, span{uint32(offset), uint32(end), color})
			}
		}
		offset = end
	}
	return language, spans
}

func (d *Document) Render(matches []Match, selected int) []string {
	return d.RenderContext(context.Background(), matches, selected, false)
}

func (d *Document) RenderContext(ctx context.Context, matches []Match, selected int, light bool) []string {
	result := make([]string, len(d.lines))
	colors := make(map[chroma.Colour]string)
	matchBackground, selectedBackground := "\x1b[4;48;2;57;70;59m", "\x1b[4;48;2;87;67;25m"
	if light {
		matchBackground, selectedBackground = "\x1b[4;48;2;214;233;217m", "\x1b[4;48;2;243;218;167m"
	}
	var offset, styling, hit int
	for i, line := range d.lines {
		if ctx.Err() != nil {
			return nil
		}
		var out strings.Builder
		end := offset + len(line)
		for at := offset; at < end; {
			for styling < len(d.spans) && int(d.spans[styling].end) <= at {
				styling++
			}
			for hit < len(matches) && int(matches[hit].End) <= at {
				hit++
			}
			stop := end
			color := ""
			if styling < len(d.spans) {
				s := d.spans[styling]
				if at < int(s.start) {
					stop = min(stop, int(s.start))
				} else {
					stop = min(stop, int(s.end))
					color = colors[s.color]
					if color == "" {
						tone := s.color
						if variant, ok := lightColors[tone]; light && ok {
							tone = variant
						}
						color = colorEscape(tone)
						colors[s.color] = color
					}
				}
			}
			background := ""
			if hit < len(matches) {
				m := matches[hit]
				if at < int(m.Start) {
					stop = min(stop, int(m.Start))
				} else {
					end := int(m.End)
					background = matchBackground
					if hit == selected {
						background = selectedBackground
					} else {
						for j := hit + 1; j < len(matches) && j != selected && end < stop && matches[j].Start == uint32(end); j++ {
							end = int(matches[j].End)
						}
					}
					stop = min(stop, end)
				}
			}
			out.WriteString(color)
			out.WriteString(background)
			out.WriteString(strings.ReplaceAll(d.Source[at:stop], "\t", "    "))
			if color != "" || background != "" {
				out.WriteString("\x1b[0m")
			}
			at = stop
		}
		result[i] = out.String()
		offset = end + 1
	}
	return result
}

func colorEscape(color chroma.Colour) string {
	return "\x1b[38;2;" + strconv.Itoa(int(color.Red())) + ";" + strconv.Itoa(int(color.Green())) + ";" + strconv.Itoa(int(color.Blue())) + "m"
}
