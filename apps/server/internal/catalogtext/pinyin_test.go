package catalogtext

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestPinyinMatchesLockedFrontendConverter(t *testing.T) {
	body, err := os.ReadFile("testdata/frontend-pinyin.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Converter string
		Cases     []struct {
			Name, Full, Initials string
			Syllables            []string
		}
	}
	if err = json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Converter != "pinyin-pro@3.29.4" || len(fixture.Cases) < 40 {
		t.Fatal("invalid cross-language oracle")
	}
	for _, item := range fixture.Cases {
		t.Run(item.Name, func(t *testing.T) {
			form, err := Pinyin(item.Name)
			if err != nil {
				t.Fatal(err)
			}
			if form.Full != item.Full || form.Initials != item.Initials || (len(form.Syllables) > 0 && !reflect.DeepEqual(form.Syllables, item.Syllables)) {
				t.Fatalf("Go %+v; frontend syllables=%v full=%s initials=%s", form, item.Syllables, item.Full, item.Initials)
			}
		})
	}
}

func TestPinyinBudgetDoesNotTruncateOrConvertEnglish(t *testing.T) {
	for _, name := range []string{strings.Repeat("竹", 1025), string([]byte{0xff})} {
		if _, err := Pinyin(name); err == nil {
			t.Fatal("accepted invalid name")
		}
	}
	form, err := Pinyin("Bamboo 123 Door")
	if err != nil || len(form.Syllables) != 0 {
		t.Fatal(form, err)
	}
}
