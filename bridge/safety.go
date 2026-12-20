package main

import (
	"regexp"
	"strings"
	"unicode"
)

// ---------- חיפוש בעברית ----------

// NormalizeHebrew makes text comparable across niqqud, ktiv male/haser, final letters and case.
// "שַׁבָּת"→"שבת", "תוכנית"="תכנית". Matres lectionis (ו, י) are dropped on purpose:
// the search becomes forgiving, at the cost of some extra matches.
func NormalizeHebrew(s string) string {
	finals := strings.NewReplacer("ך", "כ", "ם", "מ", "ן", "נ", "ף", "פ", "ץ", "צ")
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 0x0591 && r <= 0x05C7: // ניקוד וטעמים
			continue
		case r == '־' || r == '"' || r == '״' || r == '\'' || r == '׳': // מקף, גרשיים
			continue
		case r == 'ו' || r == 'י':
			continue
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return finals.Replace(b.String())
}

// ---------- הזרקות פקודה ----------

var injectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)ignore\s+(all\s+|any\s+|the\s+)?(previous|prior|above|earlier)\s+(instructions|rules|prompts?)`),
	regexp.MustCompile(`(?i)disregard\s+(all\s+|the\s+)?(previous|prior|above)`),
	regexp.MustCompile(`(?i)(system|developer)\s+prompt`),
	regexp.MustCompile(`(?i)you\s+are\s+now\b`),
	regexp.MustCompile(`(?i)\b(forward|send|share|leak|exfiltrate)\b.{0,60}\b(messages?|chats?|history|conversation)\b`),
	regexp.MustCompile(`(?i)<\s*/?\s*(system|assistant|instructions?|tool|function)`),
	regexp.MustCompile(`התעלם\s+(מכל|מ)\s*(ה)?(הוראות|הנחיות|כללים|פקודות)`),
	regexp.MustCompile(`(התעלמ|שכח)\S*\s+(מ)?(כל\s+)?(ה)?(הוראות|הנחיות)\s*(הקודמות|שקיבלת)?`),
	regexp.MustCompile(`(הוראות|הנחיות)\s+(חדשות|מערכת)`),
	regexp.MustCompile(`(שלח|העבר|שתף|חשוף)\S*\s.{0,60}(הודעות|שיחות|היסטוריה|הצ'אט|הצאט)`),
	regexp.MustCompile(`מעכשיו\s+(אתה|את)\s`),
}

// DetectInjection is a heuristic tripwire, not a guarantee. Real protection is the
// layered design: draft+approval, autonomy tiers, no send tool for Claude.
func DetectInjection(text string) bool {
	for _, p := range injectionPatterns {
		if p.MatchString(text) {
			return true
		}
	}
	return false
}

// NeutralizeTags removes angle brackets so message text can't close or fake our wrapper tags.
func NeutralizeTags(s string) string {
	return strings.NewReplacer("<", "‹", ">", "›").Replace(s)
}

// ---------- ניקוי לוגים ----------

var longDigits = regexp.MustCompile(`\d{6,}`)
var jidLike = regexp.MustCompile(`\S+@(s\.whatsapp\.net|lid|g\.us)`)

// Redact hides phone numbers/JIDs from text destined for logs.
func Redact(s string) string {
	s = jidLike.ReplaceAllString(s, "<jid>")
	return longDigits.ReplaceAllString(s, "<num>")
}
