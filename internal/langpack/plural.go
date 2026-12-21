package langpack

import (
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Category is the plural category of a whole number in lang, by the cardinal rules of CLDR (as the browser's
// Intl.PluralRules has them): "one", "other", and in some languages "zero", "two", "few" or "many". A language CLDR
// does not know counts like English.
func Category(lang string, count int) string {
	return category(plural.Cardinal, lang, count)
}

// OrdinalCategory is the category of a number as an ordinal one ("1st", "2nd"): in English "one", "two", "few" and
// "other".
func OrdinalCategory(lang string, number int) string {
	return category(plural.Ordinal, lang, number)
}

func category(rules *plural.Rules, lang string, number int) string {
	tag, err := language.Parse(lang)
	if err != nil {
		tag = language.English
	}
	if number < 0 {
		number = -number
	}
	switch rules.MatchPlural(tag, number, 0, 0, 0, 0) {
	case plural.Zero:
		return "zero"
	case plural.One:
		return "one"
	case plural.Two:
		return "two"
	case plural.Few:
		return "few"
	case plural.Many:
		return "many"
	}
	return "other"
}
