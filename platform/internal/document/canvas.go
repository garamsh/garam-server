package document

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
)

// A canvas is a document in FormatCanvas (ADR-0229, ADR-0277). Its content is the
// text the page's Excalidraw editor writes: a signature line, then for
// each page a "# " line holding {"id","name"} and the page's elements,
// one JSON object a line in drawing order. One element is one line, so
// the line merge keeps two edits to different elements apart.
const (
	// CanvasSignature is the first line of a canvas.
	CanvasSignature = "garam-canvas 1"
	canvasPage      = "# "
)

// The limits on a canvas, beside MaxContentBytes for the whole of it.
const (
	MaxCanvasPages       = 32
	MaxPageElements      = 1000
	MaxElementBytes      = 16 << 10
	MaxPageNameRunes     = 200
	maxCanvasCoordinate  = 1e7
	maxCanvasStrokeWidth = 100
	maxCanvasFontSize    = 1000
	maxCanvasPoints      = 5000
	maxCanvasTextBytes   = 8 << 10
)

// ErrCanvas is canvas content the hub cannot read as pages of elements;
// the error that wraps it says which line and why.
var ErrCanvas = errorx.NewWithCode(errorx.KindInvalidArgument, "document.canvas",
	fmt.Sprintf("a canvas is the line %q, then pages: a %q line with {\"id\",\"name\"}, and its elements, one JSON object a line", CanvasSignature, canvasPage), nil)

// CanvasPage is one page of a canvas.
type CanvasPage struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Elements []CanvasElement `json:"elements"`
}

// CanvasElement is one element of a page: the fields the hub draws and
// checks, and the line it came from, whole, so what the hub does not
// know of an Excalidraw element is kept.
type CanvasElement struct {
	ID              string       `json:"id"`
	Type            string       `json:"type"`
	X               float64      `json:"x"`
	Y               float64      `json:"y"`
	Width           float64      `json:"width"`
	Height          float64      `json:"height"`
	Angle           float64      `json:"angle"`
	StrokeColor     string       `json:"strokeColor"`
	BackgroundColor string       `json:"backgroundColor"`
	StrokeWidth     *float64     `json:"strokeWidth"`
	Opacity         *float64     `json:"opacity"`
	Points          [][2]float64 `json:"points"`
	Text            string       `json:"text"`
	FontSize        float64      `json:"fontSize"`
	Name            string       `json:"name"`
	FileID          string       `json:"fileId"`
	IsDeleted       bool         `json:"isDeleted"`
	Raw             string       `json:"-"`
}

// elementTypes are the types of element a canvas holds.
var elementTypes = []string{
	"rectangle", "diamond", "ellipse", "arrow", "line", "freedraw", "text", "frame", "image",
}

// canvasColor is a color the SVG may carry: a hex color, a function
// color of numbers, or a plain name.
var canvasColor = regexp.MustCompile(`^(?:#[0-9a-fA-F]{3,8}|[a-zA-Z]{1,30}|(?:rgb|hsl)a?\([0-9 ,.%/]{1,60}\))$`)

// ParseCanvas reads content as a canvas, or says why it is none.
func ParseCanvas(content string) ([]CanvasPage, error) {
	if len(content) > MaxContentBytes {
		return nil, ErrTooLarge
	}
	lines := strings.Split(content, "\n")
	if lines[0] != CanvasSignature {
		return nil, canvasLine(1, "line 1 is not the signature")
	}
	var pages []CanvasPage
	ids := map[string]bool{}
	elements := map[string]bool{}
	for i, line := range lines[1:] {
		n := i + 2
		switch {
		case strings.HasPrefix(line, canvasPage):
			if len(pages) == MaxCanvasPages {
				return nil, canvasLine(n, fmt.Sprintf("line %d: a canvas has at most %d pages", n, MaxCanvasPages))
			}
			var p CanvasPage
			if err := json.Unmarshal([]byte(line[len(canvasPage):]), &p); err != nil {
				return nil, canvasLine(n, fmt.Sprintf("line %d: the page is not JSON with an id and a name", n))
			}
			if p.ID == "" || ids[p.ID] {
				return nil, canvasLine(n, fmt.Sprintf("line %d: a page needs an id no other has", n))
			}
			if utf8.RuneCountInString(p.Name) > MaxPageNameRunes {
				return nil, canvasLine(n, fmt.Sprintf("line %d: a page's name is at most %d characters", n, MaxPageNameRunes))
			}
			ids[p.ID] = true
			p.Elements = []CanvasElement{}
			pages = append(pages, p)
			elements = map[string]bool{}
		case line == "":
			if i != len(lines)-2 {
				return nil, canvasLine(n, fmt.Sprintf("line %d is empty", n))
			}
		default:
			if len(pages) == 0 {
				return nil, canvasLine(n, fmt.Sprintf("line %d: an element comes before any page", n))
			}
			e, err := parseElement(line)
			if err != nil {
				return nil, canvasLine(n, fmt.Sprintf("line %d: %s", n, err))
			}
			if elements[e.ID] {
				return nil, canvasLine(n, fmt.Sprintf("line %d: the element id %q stands twice on the page", n, e.ID))
			}
			elements[e.ID] = true
			p := &pages[len(pages)-1]
			if len(p.Elements) == MaxPageElements {
				return nil, canvasLine(n, fmt.Sprintf("line %d: a page has at most %d elements", n, MaxPageElements))
			}
			p.Elements = append(p.Elements, e)
		}
	}
	if len(pages) == 0 {
		return nil, errorx.Wrap(ErrCanvas, "a canvas has a page")
	}
	return pages, nil
}

func parseElement(line string) (CanvasElement, error) {
	if len(line) > MaxElementBytes {
		return CanvasElement{}, fmt.Errorf("an element is at most %d bytes", MaxElementBytes)
	}
	var e CanvasElement
	dec := json.NewDecoder(strings.NewReader(line))
	if err := dec.Decode(&e); err != nil || dec.More() {
		return CanvasElement{}, fmt.Errorf("the element is not one JSON object with the fields of an Excalidraw element")
	}
	e.Raw = line
	if e.ID == "" {
		return CanvasElement{}, fmt.Errorf("an element needs an id")
	}
	if !slices.Contains(elementTypes, e.Type) {
		return CanvasElement{}, fmt.Errorf("an element's type is one of %s", strings.Join(elementTypes, ", "))
	}
	for _, v := range []float64{e.X, e.Y, e.Width, e.Height} {
		if math.IsNaN(v) || math.Abs(v) > maxCanvasCoordinate {
			return CanvasElement{}, fmt.Errorf("a position and a size are numbers within ±%g", maxCanvasCoordinate)
		}
	}
	if e.StrokeWidth != nil && (*e.StrokeWidth < 0 || *e.StrokeWidth > maxCanvasStrokeWidth) {
		return CanvasElement{}, fmt.Errorf("strokeWidth is 0 to %d", maxCanvasStrokeWidth)
	}
	if e.Opacity != nil && (*e.Opacity < 0 || *e.Opacity > 100) {
		return CanvasElement{}, fmt.Errorf("opacity is 0 to 100")
	}
	if e.FontSize < 0 || e.FontSize > maxCanvasFontSize {
		return CanvasElement{}, fmt.Errorf("fontSize is 0 to %d", maxCanvasFontSize)
	}
	if len(e.Points) > maxCanvasPoints {
		return CanvasElement{}, fmt.Errorf("an element has at most %d points", maxCanvasPoints)
	}
	for _, p := range e.Points {
		if math.Abs(p[0]) > maxCanvasCoordinate || math.Abs(p[1]) > maxCanvasCoordinate {
			return CanvasElement{}, fmt.Errorf("a point is within ±%g", maxCanvasCoordinate)
		}
	}
	if len(e.Text) > maxCanvasTextBytes {
		return CanvasElement{}, fmt.Errorf("an element's text is at most %d bytes", maxCanvasTextBytes)
	}
	for _, c := range []string{e.StrokeColor, e.BackgroundColor} {
		if c != "" && !canvasColor.MatchString(c) {
			return CanvasElement{}, fmt.Errorf("%q is not a color", c)
		}
	}
	return e, nil
}

// canvasLine is ErrCanvas for the line n of the content, which the page
// words with the number so the person finds it.
func canvasLine(n int, why string) error {
	return errorx.WrapWithCode(ErrCanvas, "document.canvas_line", why,
		map[string]string{"line": strconv.Itoa(n)})
}
