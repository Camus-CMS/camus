package admin

import (
	"testing"

	"github.com/camus-cms/camus/internal/model"
)

// A translation that is no mapping stays as it is, for the check to say what is wrong with it.
func TestTidyMetaKeepsATranslationThatIsNoMapping(t *testing.T) {
	got := tidyMeta(map[string]any{model.MetaTranslations: map[string]any{
		"en": "the stage", "de": map[string]any{"alt": "Die Bühne", "caption": ""},
	}})
	translations, _ := got[model.MetaTranslations].(map[string]any)
	if de, _ := translations["de"].(map[string]any); translations["en"] != "the stage" || len(de) != 1 {
		t.Errorf("the translations: %v", got)
	}
}
