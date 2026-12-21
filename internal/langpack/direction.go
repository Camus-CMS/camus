package langpack

import "golang.org/x/text/language"

// rightToLeft are the scripts written from right to left among those CLDR gives a language as its likely one: Arabic
// (ar, fa, ur, ps, sd, ckb, ug), Hebrew (he, yi), Thaana (dv), Syriac, N'Ko, Adlam and the like.
var rightToLeft = map[string]bool{
	"Arab": true, "Hebr": true, "Thaa": true, "Syrc": true, "Nkoo": true, "Adlm": true, "Rohg": true, "Mand": true,
	"Samr": true, "Yezi": true,
}

// Direction is how lang is written: "rtl" for a language whose likely script goes from right to left (Arabic,
// Hebrew), else "ltr". The pages of the editorial server take it from their language, so that a pack is all a language
// needs, without a direction of its own to forget.
func Direction(lang string) string {
	tag, err := language.Parse(lang)
	if err != nil {
		return "ltr"
	}
	if script, _ := tag.Script(); rightToLeft[script.String()] {
		return "rtl"
	}
	return "ltr"
}
