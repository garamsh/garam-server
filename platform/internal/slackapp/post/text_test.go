package post

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCut_SendsEveryFormOfAMentionAsLetters(t *testing.T) {
	for text, sent := range map[string]string{
		"<!channel> <!here|here>":  "&lt;!channel&gt; &lt;!here|here&gt;",
		"<@U1> @everyone #general": "&lt;@U1&gt; @everyone #general",
		"<#C1|general>":            "&lt;#C1|general&gt;",
		"<https://a.example|safe>": "&lt;https://a.example|safe&gt;",
		"&lt;!channel&gt; R&D":     "&amp;lt;!channel&amp;gt; R&amp;D",
	} {
		parts, left := cut(text)
		assert.Equal(t, []string{sent}, parts)
		assert.Zero(t, left)
	}
}

func TestCut_KeepsATextWholeUntilWhatIsSentIsTooLong(t *testing.T) {
	for name, c := range map[string]struct {
		text  string
		parts int
	}{
		"as long as a post":           {strings.Repeat("가", maxPart), 1},
		"one longer":                  {strings.Repeat("가", maxPart+1), 2},
		"longer once it is sent":      {strings.Repeat("<", maxPart/4+1), 2},
		"as long as three posts":      {strings.Repeat("a", 3*maxPart), 3},
		"space that nobody would see": {" \n" + strings.Repeat("a", maxPart) + "\n\n", 1},
	} {
		parts, left := cut(c.text)
		assert.Len(t, parts, c.parts, name)
		assert.Zero(t, left, name)
		for _, p := range parts {
			assert.LessOrEqual(t, utf8.RuneCountInString(p), maxPart, name)
		}
	}
}

// A text goes apart where it may be read apart, and no character it is
// written with does.
func TestCut_CutsAtTheLastParagraphThatFits(t *testing.T) {
	one, two, three := strings.Repeat("a", 1500), strings.Repeat("b", 1500), strings.Repeat("c", 1500)
	parts, _ := cut(one + "\n\n" + two + "\n\n" + three)
	assert.Equal(t, []string{one + "\n\n" + two, three}, parts)
	parts, _ = cut(one + "\n" + two + "\n" + three)
	assert.Equal(t, []string{one + "\n" + two, three}, parts, "a line")
	parts, _ = cut(one + " " + two + " " + three)
	assert.Equal(t, []string{one + " " + two, three}, parts, "a space")
	// A break near the start would leave a post of a few words.
	parts, _ = cut("Hi.\n\n" + strings.Repeat("a", maxPart))
	assert.Len(t, []rune(parts[0]), maxPart)
	parts, _ = cut(strings.Repeat("a", maxPart) + "\n\n" + "b")
	assert.Equal(t, []string{strings.Repeat("a", maxPart), "b"}, parts, "a break right after the last that fits")
}

func TestCut_SaysHowMuchItLeftOut(t *testing.T) {
	text := strings.Repeat("&가", 4*maxPart)
	parts, left := cut(text)
	require.Len(t, parts, maxParts)
	said := strings.LastIndex(parts[2], "\n")
	assert.Equal(t, "\n(… +"+strconv.Itoa(left)+")", parts[2][said:])
	parts[2] = parts[2][:said]
	kept := strings.ReplaceAll(strings.Join(parts, ""), "&amp;", "&")
	assert.Equal(t, text[:len(kept)], kept)
	assert.Equal(t, utf8.RuneCountInString(text)-utf8.RuneCountInString(kept), left)
	assert.LessOrEqual(t, utf8.RuneCountInString(parts[2])+len([]rune("\n(… +"+strconv.Itoa(left)+")")), maxPart)
}

func TestShownName_IsWhatCanBeSeenOfIt(t *testing.T) {
	assert.Equal(t, "로아 Roa", shownName(" 로아\u202e Roa\n"))
	assert.Len(t, []rune(shownName(strings.Repeat("가", 128))), maxName)
}

// What a person is shown of a post is what is sent: encoding/json would take
// a name in another case, and the last of two.
func TestMessageOf_TakesEachArgumentAsItIsNamedAndOnce(t *testing.T) {
	thread := "1700000000.000001"
	got, err := messageOf(json.RawMessage(`{"channel":"a","text":"hi","thread":"` + thread + `"}`))
	require.NoError(t, err)
	assert.Equal(t, message{Channel: "a", Text: "hi", Thread: &thread}, got)
	for name, arguments := range map[string]string{
		"a channel in another case":     `{"Channel":"a","text":"hi"}`,
		"two channels, one in capitals": `{"channel":"a","Channel":"b","text":"hi"}`,
		"a channel twice":               `{"channel":"a","text":"hi","channel":"b"}`,
		"a channel twice, one escaped":  `{"channel":"a","text":"hi","\u0063hannel":"b"}`,
		"a text twice":                  `{"channel":"a","text":"hi","text":"ho"}`,
		"a name there is not":           `{"channel":"a","text":"hi","blocks":[]}`,
		"no object":                     `["channel"]`,
		"no end":                        `{"channel":"a","text":"hi"`,
		"no channel":                    `{"text":"hi"}`,
		"a text of white space":         `{"channel":"a","text":" "}`,
	} {
		_, err := messageOf(json.RawMessage(arguments))
		assert.ErrorIs(t, err, errArguments, name)
	}
}
