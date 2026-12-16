// Package moderation checks a normalized copy and never rewrites player text.
package moderation

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	// Match distinctive stems anywhere, but require a word boundary for ambiguous ones.
	// Full words may contain prefixes. Joined fragments must start with
	// a recognizable stem to avoid matching phrases such as "мне банк".
	root       = `п[ие]зд|бля[дт]|ху[её]сос|залуп|муда[кч]|мудил|долбо[е]б|у[е]б(ок|ищ|ан)|[е]бан|[е]бат|[е]буч|[е]бну|пид[ао]р|г[ао]ндон|шлюх|сукин|сучар|fuck|shithead|bitch|ashole|pizd|blya[dt]|yebat|suka`
	stem       = regexp.MustCompile(root)
	joined     = regexp.MustCompile(`^(?:на|по|за|о|ни|до|вы|от|а|под|про|рас|пере|об)?(?:` + root + `)`)
	word       = regexp.MustCompile(`^((на|по|за|о|ни|до|вы|от|а|под|про|рас|пере|об)?ху[ийяюе][а-я]*|бля|су[кч](а|и|у|ой|е|ам|ами|ах|ка|ки|ок)|сволоч[а-я]*|дерьм[а-я]*|говн[а-я]*|гавн[а-я]*|мраз[иья]|еб[ауи]|ебло|ебал[а-я]*|хер(а|ня|ню|ом)?|падла|shit|blya|huy|hui|khuy|xuy|cyka)$`)
	lookalikes = strings.NewReplacer("ё", "е", "й", "и", "a", "а", "b", "в", "c", "с", "e", "е", "h", "н", "i", "и", "k", "к", "m", "м", "o", "о", "p", "р", "t", "т", "x", "х", "y", "у", "u", "и", "і", "и", "ї", "и", "є", "е", "0", "о", "3", "з", "4", "ч", "6", "б", "1", "и", "@", "а")
)

// Titles are permanent identifiers. Disallow invisible formatting that
// could make separate names indistinguishable in the ranking.
func Title(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0 && Allowed(s)
}

// Reject empty decoration and hidden direction overrides, including in tags.
func Allowed(input string) bool {
	raw := strings.ToLower(norm.NFKC.String(input))
	visible := false
	for _, r := range raw {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' || unicode.Is(unicode.Bidi_Control, r) {
			return false
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSymbol(r) {
			visible = true
		}
	}
	if !visible {
		return false
	}
	for _, variant := range []string{raw, lookalikes.Replace(raw)} {
		var b strings.Builder
		var prev rune
		for _, r := range variant {
			if unicode.Is(unicode.Cf, r) || unicode.IsMark(r) {
				continue
			}
			if !unicode.IsLetter(r) {
				r = ' '
			}
			if prev != r {
				b.WriteRune(r)
			}
			prev = r
		}
		tokens := strings.Fields(b.String())
		for i, t := range tokens {
			if stem.MatchString(strings.ReplaceAll(t, "колебан", "")) || word.MatchString(t) {
				return false
			}
			// Check short fragments separated by spaces, punctuation or emoji.
			if len([]rune(t)) > 4 {
				continue
			}
			for j := i + 1; j < len(tokens) && j <= i+9; j++ {
				if len([]rune(tokens[j])) > 6 {
					break
				}
				t += tokens[j]
				if len([]rune(t)) > 12 {
					break
				}
				if joined.MatchString(t) || word.MatchString(t) {
					return false
				}
			}
		}
	}
	return true
}
