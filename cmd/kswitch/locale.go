package main

import (
	"fmt"
	"os"
	"strings"
)

type language uint8

const (
	english language = iota
	simplifiedChinese
)

// Explicit settings override the Chinese default. "auto" opts into the
// terminal's locale, using the same precedence as LC_MESSAGES.
func tuiLanguage(setting string) (language, error) {
	if setting == "" {
		setting = os.Getenv("KSWITCH_LANG")
	}
	if strings.EqualFold(strings.TrimSpace(setting), "auto") {
		for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			if value := os.Getenv(key); value != "" {
				if localeBase(value) == "zh" {
					return simplifiedChinese, nil
				}
				break
			}
		}
		return english, nil
	}
	switch localeBase(setting) {
	case "", "zh":
		return simplifiedChinese, nil
	case "en":
		return english, nil
	default:
		return english, fmt.Errorf("unsupported TUI language %q; use zh-CN, en or auto", setting)
	}
}

func localeBase(locale string) string {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if i := strings.IndexAny(locale, "-_.@"); i >= 0 {
		return locale[:i]
	}
	return locale
}

func (l language) text(message string) string {
	if l == simplifiedChinese {
		if translated, ok := zhCN[message]; ok {
			return translated
		}
	}
	return message
}

func (l language) dependencies(values []string) string {
	if l == english {
		return strings.Join(values, ", ")
	}
	labels := make([]string, 0, len(values))
	for _, value := range values {
		labels = append(labels, l.text(value))
	}
	return strings.Join(labels, "、")
}
