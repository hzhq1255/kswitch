package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/hzhq1255/kswitch/internal/kube"
)

type language uint8

const (
	english language = iota
	simplifiedChinese
)

// "auto" opts into the terminal's locale, using the same precedence as LC_MESSAGES.
func selectLanguage(setting string, fallback language) (language, error) {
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
	case "":
		return fallback, nil
	case "zh":
		return simplifiedChinese, nil
	case "en":
		return english, nil
	default:
		return english, fmt.Errorf("不支持的语言 / unsupported language %q (zh-CN, en, auto)", setting)
	}
}

type localizedError struct {
	err     error
	message string
}

func (e localizedError) Error() string { return e.message }
func (e localizedError) Unwrap() error { return e.err }

func (l language) localize(err error) error {
	if err == nil || l == english {
		return err
	}
	message := err.Error()
	translated := l.text(message)
	if message == translated {
		if cause := errors.Unwrap(err); cause != nil {
			if prefix, ok := strings.CutSuffix(message, ": "+cause.Error()); ok {
				context := l.text(prefix)
				detail := l.localize(cause).Error()
				translated = context + ": " + detail
			}
		}
	}
	if translated != message {
		return localizedError{err, translated}
	}
	return err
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

var probeStatusNames = []string{"not probed", kube.Available, kube.Authentication, kube.Forbidden, kube.TLSError,
	kube.Network, kube.Timeout, kube.Invalid, kube.ExternalAuth, kube.Unverified}

func (l language) canonicalProbeStatus(value string) string {
	if l == simplifiedChinese {
		for _, status := range probeStatusNames {
			if value == l.text(status) {
				return status
			}
		}
	}
	return value
}
