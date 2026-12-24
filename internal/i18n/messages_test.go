package i18n

import (
	"strings"
	"sync"
	"testing"
)

func TestMessagesPrefixAndLanguage(t *testing.T) {
	en := Messages("en", "cmd.")
	zh := Messages("zh", "cmd.")

	if len(en) == 0 {
		t.Fatal("expected English entries with prefix cmd.")
	}
	if len(zh) == 0 {
		t.Fatal("expected Chinese entries with prefix cmd.")
	}
	for key := range en {
		if !strings.HasPrefix(key, "cmd.") {
			t.Errorf("en key %q does not have prefix cmd.", key)
		}
		if _, ok := zh[key]; !ok {
			t.Errorf("key %q present in en messages but missing in zh messages", key)
		}
	}
	for key := range zh {
		if !strings.HasPrefix(key, "cmd.") {
			t.Errorf("zh key %q does not have prefix cmd.", key)
		}
		if _, ok := en[key]; !ok {
			t.Errorf("key %q present in zh messages but missing in en messages", key)
		}
	}

	enShort, ok := en["cmd.root.short"]
	if !ok {
		t.Fatal("cmd.root.short missing from English messages")
	}
	zhShort, ok := zh["cmd.root.short"]
	if !ok {
		t.Fatal("cmd.root.short missing from Chinese messages")
	}
	if enShort == zhShort {
		t.Errorf("expected different translations for cmd.root.short, both %q", enShort)
	}
	if enShort != "Multi-provider AI coding tool usage monitor" {
		t.Errorf("English cmd.root.short = %q", enShort)
	}
	if zhShort != "多服务商 AI 编程工具用量监控" {
		t.Errorf("Chinese cmd.root.short = %q", zhShort)
	}
}

func TestMessagesUnknownLanguageFallsBackToEnglish(t *testing.T) {
	en := Messages("en", "cmd.root.")
	fr := Messages("fr", "cmd.root.")
	if len(en) == 0 {
		t.Fatal("expected English entries with prefix cmd.root.")
	}
	if len(fr) != len(en) {
		t.Fatalf("fallback language returned %d entries, want %d", len(fr), len(en))
	}
	for key, value := range en {
		if fr[key] != value {
			t.Errorf("fallback %q = %q, want English %q", key, fr[key], value)
		}
	}
}

func TestMessagesReturnsCopy(t *testing.T) {
	first := Messages("en", "cmd.root.")
	key := "cmd.root.short"
	orig, ok := first[key]
	if !ok {
		t.Fatalf("%q missing from messages", key)
	}
	first[key] = "mutated"
	delete(first, key)

	second := Messages("en", "cmd.root.")
	if got := second[key]; got != orig {
		t.Errorf("mutating returned map changed catalog: got %q, want %q", got, orig)
	}
}

func TestMessagesEmptyPrefixAndNoMatch(t *testing.T) {
	loadDictionaries()
	all := Messages("en", "")
	if len(all) != len(enDict) {
		t.Errorf("Messages(en, \"\") returned %d entries, want %d", len(all), len(enDict))
	}
	allZh := Messages("zh", "")
	if len(allZh) != len(zhDict) {
		t.Errorf("Messages(zh, \"\") returned %d entries, want %d", len(allZh), len(zhDict))
	}

	empty := Messages("en", "definitely.no.such.prefix.")
	if empty == nil {
		t.Error("Messages should return a non-nil map when nothing matches")
	}
	if len(empty) != 0 {
		t.Errorf("expected no entries for unmatched prefix, got %d", len(empty))
	}
}

func TestMessagesConcurrentWithT(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = Messages("en", "cmd.")
				_ = Messages("zh", "cmd.")
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = T("cmd.root.short")
			}
		}()
	}
	wg.Wait()
}
