package catalog

import (
	"slices"
	"strings"
)

// Matches 判断每个搜索词能否在 ID 或任一可搜索的元数据字段中按顺序匹配，忽略大小写。
func (e Entry) Matches(words []string) bool {
	fields := append([]string{e.ID, e.Name, e.Group}, e.Tags...)
	for _, word := range words {
		if !slices.ContainsFunc(fields, func(field string) bool { return fuzzy(field, word) }) {
			return false
		}
	}
	return true
}

func fuzzy(value, query string) bool {
	wanted := []rune(strings.ToLower(query))
	if len(wanted) == 0 {
		return true
	}
	for _, r := range strings.ToLower(value) {
		if r == wanted[0] {
			wanted = wanted[1:]
			if len(wanted) == 0 {
				return true
			}
		}
	}
	return false
}
