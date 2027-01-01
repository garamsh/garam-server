package orgexport

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxName is the most bytes of one name in the file.
const maxName = 120

// maxExtension is the most bytes of the end of an uploaded file's name
// that say what it is.
const maxExtension = 16

// reservedNames are the names Windows gives to devices, whatever follows
// the first dot.
var reservedNames = func() map[string]bool {
	out := map[string]bool{"con": true, "prn": true, "aux": true, "nul": true, "conin$": true, "conout$": true, "clock$": true}
	for _, port := range []string{"com", "lpt"} {
		for _, n := range []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³"} {
			out[port+n] = true
		}
	}
	return out
}()

// Name is what a thing is called in the file: its title made safe on
// every system, its ID, which keeps two of one title apart, and
// extension, with its dot, where it has one.
func Name(title, id, extension string) string {
	end := safeText(id) + extension
	title = cut(safeText(title), maxName-len(end)-1-len("_"))
	if title == "" {
		return cut(end, maxName)
	}
	// Windows reads a device's name up to the first dot.
	if first, _, _ := strings.Cut(title, "."); reservedNames[strings.ToLower(strings.TrimSpace(first))] {
		title = "_" + title
	}
	return title + " " + end
}

// FileName is [Name] for a file somebody uploaded, whose name keeps its
// end that says what it is. One with none is given an end, so that it is
// not called what a folder of its page is.
func FileName(name, id string) string {
	name = safeText(name)
	stem, extension := name, ".file"
	if at := strings.LastIndexByte(name, '.'); at > 0 && len(name)-at <= maxExtension && !strings.Contains(name[at:], " ") {
		stem, extension = name[:at], name[at:]
	}
	return Name(stem, id, extension)
}

// safeText is s with nothing in it that a file's name may not have
// anywhere: no separator, no control character, no mark that turns the
// direction of what follows, no two dots together, and no dot or space
// at either end.
func safeText(s string) string {
	s = strings.ToValidUTF8(s, "-")
	var out strings.Builder
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Bidi_Control, r):
		case unicode.IsControl(r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r), strings.ContainsRune(`/\:*?"<>|`, r):
			out.WriteByte('-')
		case unicode.IsSpace(r):
			out.WriteByte(' ')
		case r == '.' && strings.HasSuffix(out.String(), "."):
		default:
			out.WriteRune(r)
		}
	}
	return strings.Trim(out.String(), ". ")
}

// cut is s in at most most bytes, ended at a whole character and at no
// dot or space.
func cut(s string, most int) string {
	if len(s) <= most {
		return s
	}
	for most > 0 && !utf8.RuneStart(s[most]) {
		most--
	}
	return strings.TrimRight(s[:max(most, 0)], ". ")
}
