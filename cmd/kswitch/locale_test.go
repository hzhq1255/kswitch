package main

import "testing"

func TestTUILanguageSelection(t *testing.T) {
	t.Setenv("KSWITCH_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "en_US.UTF-8")
	assertLanguage := func(setting string, want language) {
		t.Helper()
		got, err := tuiLanguage(setting)
		if err != nil || got != want {
			t.Fatalf("tuiLanguage(%q) = %v, %v; want %v", setting, got, err, want)
		}
	}

	assertLanguage("", simplifiedChinese)
	assertLanguage("auto", english)
	t.Setenv("LC_MESSAGES", "zh_CN.UTF-8")
	assertLanguage("auto", simplifiedChinese)
	t.Setenv("LC_ALL", "en_GB.UTF-8")
	assertLanguage("auto", english)
	t.Setenv("KSWITCH_LANG", "en")
	assertLanguage("", english)
	assertLanguage("zh-CN", simplifiedChinese)
	if _, err := tuiLanguage("fr"); err == nil {
		t.Fatal("unsupported explicit language should give an error")
	}
}
