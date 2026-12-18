package main

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// miscellaneous utility functions

func integerWithMinimum(str string, min int) int {
	val, err := strconv.Atoi(str)

	// fallback for invalid or nonsensical values
	if err != nil || val < min {
		val = min
	}

	return val
}

func firstElementOf(s []string) string {
	// return first element of slice, or blank string if empty
	val := ""

	if len(s) > 0 {
		val = s[0]
	}

	return val
}

func sliceContainsString(haystack []string, needle string) bool {
	for _, item := range haystack {
		if item == needle {
			return true
		}
	}

	return false
}

func removeEntries(haystack []string, needles []string) []string {
	var res []string

	for _, hay := range haystack {
		remove := false

		for _, needle := range needles {
			if hay == needle {
				remove = true
				break
			}
		}

		if remove == true {
			continue
		}

		res = append(res, hay)
	}

	return res
}

func truncateStringAtRuneBoundary(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}

	// determine which byte to truncate at by walking backward
	// byte-by-byte until we find the start of a rune
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}

	return s[:n]
}

func buildRegex(s []string, caseSensitive bool) *regexp.Regexp {
	// build a regex from the given list of strings

	// sort input strings by length to ensure multi-word s are matched before
	// any pattern containing a subphrase of it, e.g. "van der" before "van"
	sorted := make([]string, len(s))
	copy(sorted, s)
	sort.Slice(sorted, func(i, j int) bool {
		return len(sorted[i]) > len(sorted[j])
	})

	// for each non-empty string, split into words, quote any regex chars in
	// each word, and add to pattern, matching arbitrary space between words
	var parts []string
	for _, p := range sorted {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		words := strings.Fields(p)
		for i, w := range words {
			words[i] = regexp.QuoteMeta(w)
		}
		parts = append(parts, strings.Join(words, `\s+`))
	}

	// build final pattern
	pattern := ""
	if caseSensitive == false {
		pattern = `(?i)`
	}

	pattern += `(?:` + strings.Join(parts, "|") + `|\S+)(\s+|$)`

	return regexp.MustCompile(pattern)
}

func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func normalize(s string) string {
	return strings.ToLower(collapse(s))
}
