package contentfilter

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// High-confidence sexual slang/phrases only. Ordinary words such as load,
// sister, dry, rub, suck and sex are deliberately not standalone rules.
var explicitPhrases = []string{
	"coochie",
	"creampie", "creampied", "creampies", "creampieing", "cum", "cums", "cumming", "cuming",
	"cumshot", "cumshots", "cumslut", "cumdump", "cumbucket", "blowjob", "blowjobs",
	"handjob", "handjobs", "deepthroat", "fap", "fapping", "suck cok", "suck cock", "suck dick",
	"suck my cock", "suck my dick", "suck your cock", "suck your dick",
	"busted a load", "bust a load", "busting a load", "busted a nut", "bust a nut",
	"full of my load", "full of your load", "full of his load",
	"small dick", "small cock", "suck a dick", "suck a cock",
	"came inside her", "came inside him", "came inside you",
}

var explicitRules = phraseRules(explicitPhrases)

// This is intentionally narrower than general profanity masking. These are
// high-confidence abuse triggers, plus the anatomical words requested by the
// operator. Never add short/ambiguous racial epithets or substring rules here.
var silentIPRules = phraseRules([]string{
	"nigger", "niggers", "nigga", "niggas", "niglet", "jigaboo", "jiggaboo",
	"sandnigger", "porchmonkey", "faggot", "faggots",
	"pussy", "pussies", "cum", "cums", "cumming", "cumshot", "cumshots",
	"anal", "rectum", "rectums", "coochie", "creampie", "creampied",
	"blowjob", "blowjobs", "handjob", "handjobs",
})

func TriggersSilentIP(message string) bool {
	text := strings.ReplaceAll(moderationText(message), "cum laude", "academic honors")
	for _, rule := range silentIPRules {
		if rule.MatchString(text) {
			return true
		}
	}
	return RejectChat(message) != ""
}

var offensiveNameTerms = []string{"coochie", "creampie", "cumshot", "cumslut", "cumdump", "cumbucket", "blowjob", "handjob", "deepthroat"}

// Short terms must match a whole word in the original normalized name, before
// compactName removes separators. Substring matching would reject Assumption,
// Shitara, Hancock, and Scunthorpe. Dick remains allowed as a real given name.
// These rules reject names only; they do not add chat/IP shadow-ban triggers.
var wholeWordNameRules = phraseRules([]string{
	"ass", "asses", "arse", "arses", "shit", "shits", "shitty",
	"cock", "cocks", "tits", "boob", "boobs", "anus", "penis", "vagina",
	"anal", "rectum", "rectums", "porn", "cunt", "cunts",
})

var sexualRelationshipName = regexp.MustCompile(`^(?:my|your)?(?:sister|brother|mother|father|mom|dad|daughter|son)s?(?:tiny|little|tight)?(?:anus|sphincter|tits|penis|vagina)$`)
var repeatedNameRules = func() []*regexp.Regexp {
	var rules []*regexp.Regexp
	for _, term := range append(append([]string{}, offensiveNameTerms...), "pussy", "fuck", "asshole") {
		var pattern strings.Builder
		for _, letter := range term {
			pattern.WriteRune(letter)
			pattern.WriteByte('+')
		}
		rules = append(rules, regexp.MustCompile(pattern.String()))
	}
	return rules
}()

// Normalize only for comparison; never rewrite the message displayed to users.
// Do not transliterate arbitrary scripts or use edit-distance matching.
func moderationText(value string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(norm.NFKC.String(value)) {
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if mapped, ok := leetMap[r]; ok {
			r = mapped
		}
		out.WriteRune(r)
	}
	return out.String()
}

func phraseRules(phrases []string) []*regexp.Regexp {
	rules := make([]*regexp.Regexp, 0, len(phrases))
	for _, phrase := range phrases {
		var pattern strings.Builder
		pattern.WriteString(`(^|[^\pL\pN])`)
		for i, word := range strings.Fields(phrase) {
			if i > 0 {
				pattern.WriteString(`[\s._-]+`)
			}
			// Spelled-out single letters are evasion; joining arbitrary words
			// would incorrectly reject ordinary phrases such as cream pie.
			pattern.WriteString(`(?:`)
			for variant, separator := range []string{`[._-]*`, `\s+`} {
				if variant > 0 {
					pattern.WriteByte('|')
				}
				for j, r := range word {
					if j > 0 {
						pattern.WriteString(separator)
					}
					pattern.WriteString(regexp.QuoteMeta(string(r)))
					pattern.WriteByte('+')
				}
			}
			pattern.WriteByte(')')
		}
		pattern.WriteString(`($|[^\pL\pN])`)
		rules = append(rules, regexp.MustCompile(pattern.String()))
	}
	return rules
}

// RejectChat returns a reason code, not the matched private message.
func RejectChat(message string) string {
	text := moderationText(message)
	// Latin academic honors are an ordinary use of this otherwise explicit word.
	text = strings.ReplaceAll(text, "cum laude", "academic honors")
	for _, rule := range explicitRules {
		if rule.MatchString(text) {
			return "explicit-sexual-content"
		}
	}
	return ""
}

// OffensiveName is separate from reservations/format rules: old benign names
// must not be swept up by an offensive-name cleanup.
func OffensiveName(name string) bool {
	text := moderationText(name)
	for _, rule := range wholeWordNameRules {
		if rule.MatchString(text) {
			return true
		}
	}
	compact := compactName(text)
	if sexualRelationshipName.MatchString(compact) || compact == "asshoe" {
		return true
	}
	for _, rule := range repeatedNameRules {
		if rule.MatchString(compact) {
			return true
		}
	}
	for _, term := range append(append([]string{}, disallowedNameFragments...), offensiveNameTerms...) {
		if strings.Contains(compact, term) {
			return true
		}
	}
	return RejectChat(name) != ""
}

func PublicName(name string) string {
	if OffensiveName(name) {
		return "Player"
	}
	return name
}
