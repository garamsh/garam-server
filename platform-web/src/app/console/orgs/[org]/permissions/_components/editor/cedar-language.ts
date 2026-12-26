// Colours of Cedar, by its words alone. It only paints: what the text
// means is the policy service's to say.
import { StreamLanguage } from "@codemirror/language";

const KEYWORDS = new Set(
  "permit forbid when unless principal action resource context in is has like if then else true false".split(
    " ",
  ),
);

export const cedarLanguage = StreamLanguage.define({
  token(stream) {
    if (stream.eatSpace()) return null;
    if (stream.match("//")) {
      stream.skipToEnd();
      return "comment";
    }
    if (stream.match(/^"(?:[^"\\]|\\.)*"?/)) return "string";
    // A name before `::` is a type.
    if (stream.match(/^[A-Za-z_]\w*(?=::)/)) return "typeName";
    const word = stream.match(/^[A-Za-z_]\w*/) as RegExpMatchArray | null;
    if (word) return KEYWORDS.has(word[0]) ? "keyword" : null;
    stream.next();
    return null;
  },
});
