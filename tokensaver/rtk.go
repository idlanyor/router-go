// Package tokensaver ports the RTK, Caveman, and Ponytail token savers from
// api/src/open-sse/rtk. testdata/rtk_golden.json holds the JavaScript output.
package tokensaver

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"
)

const (
	rawCap          = 10 << 20
	minCompressSize = 500
	detectWindow    = 1024
	truncateHead    = 120
	truncateTail    = 60
	truncateMin     = 250
)

var (
	reGitDiff      = regexp.MustCompile(`(?m)^diff --git `)
	reGitDiffHunk  = regexp.MustCompile(`(?m)^@@ `)
	reGitStatus    = regexp.MustCompile(`(?m)^On branch |^nothing to commit|^Changes (not |to be )|^Untracked files:`)
	reGitLog       = regexp.MustCompile(`(?m)^[*|/\\ ]*commit [0-9a-f]{7,40}\r?$`)
	rePorcelain    = regexp.MustCompile(`(?m)^[ MADRCU?!][ MADRCU?!] \S`)
	reBuildOutput  = regexp.MustCompile(`(?im)^(npm (warn|error|ERR!)|yarn (warn|error)|\s*Compiling\s+\S+|\s*Downloading\s+\S+|added \d+ package|\[ERROR\]|BUILD (SUCCESS|FAILED)|\s*Finished\s+|Successfully (installed|built)|ERROR:)`)
	reTreeGlyph    = regexp.MustCompile(`[├└]──|│  `)
	reLSRow        = regexp.MustCompile(`(?m)^[-dlbcps][rwx-]{9}`)
	reLSTotal      = regexp.MustCompile(`(?m)^total \d+\r?$`)
	reSearchHeader = regexp.MustCompile(`^Result of search in '[^']*' \(total (\d+) files?\):`)
	reNumbered     = regexp.MustCompile(`^\s*\d+\|`)
	reDigits       = regexp.MustCompile(`^\d+$`)
	reDrivePath    = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
)

type filter func(string) string

// compress returns the filtered text, or the input when filtering would not shrink it.
func compress(text string) (out string) {
	size := jsLength(text)
	if size < minCompressSize || size > rawCap {
		return text
	}
	defer func() {
		// Fail open: a broken filter must never break the request.
		if recover() != nil {
			out = text
		}
	}()
	apply := detect(text)
	if apply == nil {
		return text
	}
	if out = apply(text); out == "" || jsLength(out) >= size {
		return text
	}
	return out
}

// jsLength matches JavaScript's String.length, which the thresholds were written against.
func jsLength(text string) int {
	total := 0
	for _, character := range text {
		total += utf16.RuneLen(character)
	}
	return total
}

func window(text string) string {
	total := 0
	for index, character := range text {
		if total += utf16.RuneLen(character); total > detectWindow {
			return text[:index]
		}
	}
	return text
}

func detect(text string) filter {
	head := window(text)
	switch {
	case reGitLog.MatchString(head):
		return gitLog
	case reGitDiff.MatchString(head), reGitDiffHunk.MatchString(head):
		return gitDiff
	case reGitStatus.MatchString(head):
		return gitStatus
	case reBuildOutput.MatchString(head):
		// Checked before porcelain so cargo's "Compiling" is not read as git status.
		return buildOutput
	case mostlyPorcelain(head):
		return gitStatus
	}
	lines := strings.Split(head, "\n")
	filled := nonEmpty(lines)
	switch {
	case slices.ContainsFunc(filled[:min(5, len(filled))], isGrepLine):
		return grep
	case len(filled) >= 3 && !slices.ContainsFunc(filled, func(line string) bool { return !isPathLike(line) }):
		return find
	case reTreeGlyph.MatchString(head):
		return tree
	case reLSTotal.MatchString(head), len(reLSRow.FindAllString(head, -1)) >= 3:
		return ls
	case reSearchHeader.MatchString(head):
		return searchList
	case len(lines) >= truncateMin && lineNumbered(lines):
		return truncate("lines truncated (file continues)")
	case len(filled) >= 5:
		return dedupLog
	case strings.Count(text, "\n")+1 >= truncateMin:
		return truncate("lines truncated")
	}
	return nil
}

func nonEmpty(lines []string) []string {
	return slices.DeleteFunc(slices.Clone(lines), func(line string) bool { return strings.TrimSpace(line) == "" })
}

func splitGrepLine(line string) (file, number, content string, ok bool) {
	file, rest, found := strings.Cut(line, ":")
	if !found {
		return "", "", "", false
	}
	number, content, found = strings.Cut(rest, ":")
	return file, number, content, found && reDigits.MatchString(number)
}

func isGrepLine(line string) bool {
	_, _, _, ok := splitGrepLine(line)
	return ok
}

func isPathLike(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	if reDrivePath.MatchString(trimmed) {
		return true
	}
	return !strings.Contains(trimmed, ":") && (strings.HasPrefix(trimmed, ".") || strings.Contains(trimmed, "/"))
}

func mostlyPorcelain(head string) bool {
	lines := nonEmpty(strings.Split(head, "\n"))
	if len(lines) < 3 {
		return false
	}
	hits := 0
	for _, line := range lines {
		if rePorcelain.MatchString(line) {
			hits++
		}
	}
	return float64(hits)/float64(len(lines)) >= 0.6
}

func lineNumbered(lines []string) bool {
	hits, filled := 0, 0
	for _, line := range lines[:min(100, len(lines))] {
		if line == "" {
			continue
		}
		filled++
		if reNumbered.MatchString(line) {
			hits++
		}
	}
	return filled >= 5 && float64(hits)/float64(filled) >= 0.7
}
