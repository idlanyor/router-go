package tokensaver

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	reLongBranch = regexp.MustCompile(`^On branch (\S+)`)
	reStatusRow  = regexp.MustCompile(`^[ MADRCU?!][ MADRCU?!] `)
	reLongStatus = regexp.MustCompile(`^\s*(modified|new file|deleted|renamed|both modified):\s+(.+)$`)

	reCommit      = regexp.MustCompile(`(?i)^commit [0-9a-f]{7,40}$`)
	reGraphCommit = regexp.MustCompile(`(?i)^[*|/\\ ]+commit [0-9a-f]{7,40}`)
	reAuthorDate  = regexp.MustCompile(`(?i)^[*|/\\ ]*(Author|Date):`)
	reSubject     = regexp.MustCompile(`^[*|/\\ ]*    \S`)
	reStat        = regexp.MustCompile(`^\d+ file\w* changed`)
	reGraphLine   = regexp.MustCompile(`(?i)^[*|/\\ ]+([0-9a-f]{7,40}\s+.+)`)
	reOneline     = regexp.MustCompile(`^[0-9a-f]{7,40}\s+`)
	reGraphOnly   = regexp.MustCompile(`^[*|/\\ ]+$`)

	reCargoContinuation = regexp.MustCompile(`^\s*(-->|\||\d+\s*\||=)`)
	reNPMError          = regexp.MustCompile(`(?i)^(npm (ERR!|error)|yarn error)`)
	reDeprecated        = regexp.MustCompile(`(?i)^npm warn deprecated`)
	reNPMWarning        = regexp.MustCompile(`(?i)^(npm warn|yarn warn)`)
	reError             = regexp.MustCompile(`(?i)^error(\[|:)`)
	reWarning           = regexp.MustCompile(`(?i)^warning(\[|:)`)
	reFailure           = regexp.MustCompile(`(?i)^(ERROR:|\[ERROR\]|BUILD FAILED)`)
	reTaggedWarning     = regexp.MustCompile(`(?i)^\[WARNING\]`)
	reCompiling         = regexp.MustCompile(`(?i)^\s*Compiling\s+\S+`)
	reDownloading       = regexp.MustCompile(`(?i)^(\s*Downloading\s+\S+|Fetching\s+)`)
	reSummary           = regexp.MustCompile("(?i)^(added|removed|changed|audited|installed)\\s+\\d+\\s+package|^\\s*Finished\\s+|^BUILD SUCCESS|^\\d+\\s+(vulnerabilities|packages?|warnings?|errors?)|^Successfully (installed|built)|^To address .* issues|^Run `npm (audit|fund)`|packages are looking for funding")

	reLSDate = regexp.MustCompile(`\s+(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)\s+\d{1,2}\s+(\d{4}|\d{2}:\d{2})\s+`)
)

var lsNoise = []string{
	"node_modules", ".git", "target", "__pycache__", ".next", "dist", "build", ".cache", ".turbo",
	".vercel", ".pytest_cache", ".mypy_cache", ".tox", ".venv", "venv", "env", "coverage", ".nyc_output",
	".DS_Store", "Thumbs.db", ".idea", ".vscode", ".vs", "*.egg-info", ".eggs",
}

// groups keeps values under their key, remembering the order keys first appeared.
type groups struct {
	keys   []string
	values map[string][]string
}

func (g *groups) add(key, value string) {
	if g.values == nil {
		g.values = map[string][]string{}
	}
	if _, ok := g.values[key]; !ok {
		g.keys = append(g.keys, key)
	}
	g.values[key] = append(g.values[key], value)
}

// capped writes at most limit entries and reports how many were left out.
func capped(out *strings.Builder, values []string, limit int, line, more string) {
	for _, value := range values[:min(limit, len(values))] {
		fmt.Fprintf(out, line, value)
	}
	if len(values) > limit {
		fmt.Fprintf(out, more, len(values)-limit)
	}
}

func gitDiff(diff string) string {
	const maxLines, maxHunk = 500, 100
	var result []string
	file := ""
	added, removed, shown, skipped := 0, 0, 0, 0
	inHunk, truncated := false, false
	flushSkipped := func() {
		if skipped > 0 {
			result = append(result, fmt.Sprintf("  ... (%d lines truncated)", skipped))
			truncated, skipped = true, 0
		}
	}
	flushCounts := func() {
		if file != "" && (added > 0 || removed > 0) {
			result = append(result, fmt.Sprintf("  +%d -%d", added, removed))
		}
	}
	keep := func(line string) {
		if shown < maxHunk {
			result = append(result, "  "+line)
			shown++
		} else {
			skipped++
		}
	}
	for line := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git"):
			flushSkipped()
			flushCounts()
			_, after, found := strings.Cut(line, " b/")
			if !found {
				after = "unknown"
			}
			file = after
			result = append(result, "\n"+file)
			added, removed, shown, inHunk = 0, 0, 0, false
		case strings.HasPrefix(line, "@@"):
			flushSkipped()
			inHunk, shown = true, 0
			result = append(result, "  "+line)
		case inHunk:
			if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
				added++
				keep(line)
			} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
				removed++
				keep(line)
			} else if shown < maxHunk && !strings.HasPrefix(line, `\`) && shown > 0 {
				result = append(result, "  "+line)
				shown++
			}
		}
		if len(result) >= maxLines {
			result = append(result, "\n... (more changes truncated)")
			truncated = true
			break
		}
	}
	flushSkipped()
	flushCounts()
	if truncated {
		result = append(result, "[full diff: rtk git diff --no-compact]")
	}
	return strings.Join(result, "\n")
}

func gitStatus(input string) string {
	branch := ""
	var staged, modified, untracked []string
	conflicts := 0
	for raw := range strings.SplitSeq(input, "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if match := reLongBranch.FindStringSubmatch(raw); match != nil {
			branch = match[1]
			continue
		}
		if rest, ok := strings.CutPrefix(raw, "##"); ok {
			branch = strings.TrimLeft(rest, " \t\r")
			continue
		}
		if reStatusRow.MatchString(raw) {
			x, y, file := raw[0], raw[1], raw[3:]
			if raw[:2] == "??" {
				untracked = append(untracked, file)
				continue
			}
			if strings.IndexByte("MADRC", x) >= 0 {
				staged = append(staged, file)
			} else if x == 'U' {
				conflicts++
			}
			if y == 'M' || y == 'D' {
				modified = append(modified, file)
			}
			continue
		}
		if match := reLongStatus.FindStringSubmatch(strings.TrimSuffix(raw, "\r")); match != nil {
			path := strings.TrimSpace(match[2])
			switch match[1] {
			case "both modified":
				conflicts++
			case "modified", "deleted":
				modified = append(modified, path)
			default:
				staged = append(staged, path)
			}
		}
	}
	var out strings.Builder
	if branch != "" {
		fmt.Fprintf(&out, "* %s\n", branch)
	}
	for _, section := range []struct {
		title string
		files []string
	}{{"+ Staged", staged}, {"~ Modified", modified}, {"? Untracked", untracked}} {
		if len(section.files) > 0 {
			fmt.Fprintf(&out, "%s: %d files\n", section.title, len(section.files))
			capped(&out, section.files, 10, "   %s\n", "   ... +%d more\n")
		}
	}
	if conflicts > 0 {
		fmt.Fprintf(&out, "conflicts: %d files\n", conflicts)
	}
	if len(staged)+len(modified)+len(untracked)+conflicts == 0 {
		out.WriteString("clean — nothing to commit\n")
	}
	return strings.TrimRight(out.String(), "\n")
}

func gitLog(input string) string {
	var out []string
	skipped, inCommit, subjectSeen := 0, false, false
	push := func(line string) {
		if len(out) < 200 {
			out = append(out, line)
		} else {
			skipped++
		}
	}
	for raw := range strings.SplitSeq(input, "\n") {
		line := strings.TrimRight(raw, " \t\r\f\v")
		trimmed := strings.TrimSpace(line)
		if reCommit.MatchString(trimmed) || reGraphCommit.MatchString(trimmed) {
			inCommit, subjectSeen = true, false
			push(line)
			continue
		}
		if inCommit {
			switch {
			case reAuthorDate.MatchString(trimmed):
				push(trimmed)
			case trimmed == "":
			case !subjectSeen && reSubject.MatchString(line):
				push("  Subject: " + trimmed)
				subjectSeen = true
			case reStat.MatchString(trimmed):
				push("  " + trimmed)
			case strings.HasPrefix(trimmed, "diff --git "):
				push("  ... diff body omitted")
			}
			continue
		}
		if match := reGraphLine.FindStringSubmatch(trimmed); match != nil {
			push(match[1])
		} else if reOneline.MatchString(trimmed) {
			push(trimmed)
		} else if !(reGraphOnly.MatchString(trimmed) && strings.ContainsAny(trimmed, `*|/\`)) {
			push(trimmed)
		}
	}
	if skipped > 0 {
		out = append(out, fmt.Sprintf("... (%d more lines)", skipped))
	}
	return cmp.Or(strings.Join(out, "\n"), input)
}

func buildOutput(input string) string {
	var errs, warnings, deprecations, summary []string
	compiling, downloading, inCargo := 0, 0, false
	for line := range strings.SplitSeq(input, "\n") {
		trimmed := strings.TrimSpace(line)
		if inCargo {
			if trimmed == "" {
				inCargo = false
				continue
			}
			if reCargoContinuation.MatchString(line) {
				errs = append(errs, line)
				continue
			}
			inCargo = false
		}
		switch {
		case trimmed == "":
		case reNPMError.MatchString(trimmed):
			errs = append(errs, line)
		case reDeprecated.MatchString(trimmed):
			deprecations = append(deprecations, line)
		case reNPMWarning.MatchString(trimmed):
			warnings = append(warnings, line)
		case reError.MatchString(trimmed), strings.HasPrefix(trimmed, "error -->"):
			errs, inCargo = append(errs, line), true
		case reWarning.MatchString(trimmed), strings.HasPrefix(trimmed, "warning -->"):
			warnings, inCargo = append(warnings, line), true
		case reFailure.MatchString(trimmed):
			errs = append(errs, line)
		case reTaggedWarning.MatchString(trimmed):
			warnings = append(warnings, line)
		case reCompiling.MatchString(trimmed):
			compiling++
		case reDownloading.MatchString(trimmed):
			downloading++
		case reSummary.MatchString(trimmed):
			summary = append(summary, line)
		}
	}
	var out strings.Builder
	capped(&out, deprecations, 3, "%s\n", "... +%d more deprecated packages\n")
	if compiling > 0 {
		fmt.Fprintf(&out, "Compiled %d packages\n", compiling)
	}
	if downloading > 0 {
		fmt.Fprintf(&out, "Downloaded %d packages\n", downloading)
	}
	for _, line := range errs {
		out.WriteString(line + "\n")
	}
	capped(&out, warnings, 5, "%s\n", "... +%d more warnings\n")
	for _, line := range summary {
		out.WriteString(line + "\n")
	}
	return cmp.Or(strings.TrimRight(out.String(), "\n"), input)
}

func dedupLog(input string) string {
	const maxLines = 2000
	var out []string
	previous, run, blank, has := "", 0, 0, false
	flush := func() {
		if has && run > 1 {
			out = append(out, fmt.Sprintf("  ... (%d duplicate lines)", run-1))
		}
	}
	for line := range strings.SplitSeq(input, "\n") {
		if strings.TrimSpace(line) == "" {
			if blank < 1 {
				out = append(out, line)
			}
			blank++
			flush()
			has, run = false, 0
			continue
		}
		blank = 0
		if has && line == previous {
			run++
			continue
		}
		flush()
		out = append(out, line)
		previous, has, run = line, true, 1
		if len(out) >= maxLines {
			out = append(out, fmt.Sprintf("... (truncated at %d lines)", maxLines))
			return strings.Join(out, "\n")
		}
	}
	flush()
	return strings.Join(out, "\n")
}

func find(input string) string {
	lines := nonEmpty(strings.Split(input, "\n"))
	if len(lines) == 0 {
		return input
	}
	var dirs groups
	for _, path := range lines {
		dir, base := ".", path
		if index := strings.LastIndexAny(path, `/\`); index >= 0 {
			dir, base = cmp.Or(path[:index], "/"), path[index+1:]
		}
		dirs.add(dir, base)
	}
	slices.Sort(dirs.keys)
	var out strings.Builder
	fmt.Fprintf(&out, "%d files in %d dirs:\n\n", len(lines), len(dirs.keys))
	for _, dir := range dirs.keys[:min(20, len(dirs.keys))] {
		files := dirs.values[dir]
		fmt.Fprintf(&out, "%s/  (%d)\n", strings.ReplaceAll(dir, `\`, "/"), len(files))
		capped(&out, files, 10, "  %s\n", "  +%d\n")
	}
	if len(dirs.keys) > 20 {
		fmt.Fprintf(&out, "\n+%d more dirs\n", len(dirs.keys)-20)
	}
	return out.String()
}

func grep(input string) string {
	var files groups
	total := 0
	for line := range strings.SplitSeq(input, "\n") {
		if file, number, content, ok := splitGrepLine(line); ok {
			total++
			files.add(file, fmt.Sprintf("%4s: %s", number, strings.TrimSpace(content)))
		}
	}
	if total == 0 {
		return input
	}
	slices.Sort(files.keys)
	var out strings.Builder
	fmt.Fprintf(&out, "%d matches in %dF:\n\n", total, len(files.keys))
	for _, file := range files.keys {
		matches := files.values[file]
		fmt.Fprintf(&out, "[file] %s (%d):\n", file, len(matches))
		capped(&out, matches, 10, "  %s\n", "  +%d\n")
		out.WriteString("\n")
	}
	return out.String()
}

func humanSize(bytes int64) string {
	// Sizes divide by powers of two, so this rounds ties upward exactly like JavaScript's toFixed.
	tenths := func(unit float64) float64 { return math.Floor(float64(bytes)/unit*10+0.5) / 10 }
	switch {
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1fM", tenths(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1fK", tenths(1<<10))
	}
	return fmt.Sprintf("%dB", bytes)
}

func ls(input string) string {
	var dirs, files []string
	extensions := map[string]int{}
	var order []string
	for line := range strings.SplitSeq(input, "\n") {
		if strings.HasPrefix(line, "total ") || line == "" {
			continue
		}
		date := reLSDate.FindStringIndex(line)
		if date == nil {
			continue
		}
		name := line[date[1]:]
		before := strings.Fields(line[:date[0]])
		if len(before) < 4 || name == "." || name == ".." || slices.Contains(lsNoise, name) {
			continue
		}
		var size int64
		for _, field := range slices.Backward(before) {
			if n, err := strconv.ParseInt(field, 10, 64); err == nil && strconv.FormatInt(n, 10) == field {
				size = n
				break
			}
		}
		switch before[0][0] {
		case 'd':
			dirs = append(dirs, name)
		case '-', 'l':
			extension := "no ext"
			if dot := strings.LastIndex(name, "."); dot > 0 {
				extension = name[dot:]
			}
			if extensions[extension] == 0 {
				order = append(order, extension)
			}
			extensions[extension]++
			files = append(files, name+"  "+humanSize(size))
		}
	}
	if len(dirs) == 0 && len(files) == 0 {
		return input
	}
	var out strings.Builder
	for _, dir := range dirs {
		out.WriteString(dir + "/\n")
	}
	for _, file := range files {
		out.WriteString(file + "\n")
	}
	fmt.Fprintf(&out, "\nSummary: %d files, %d dirs", len(files), len(dirs))
	if len(order) > 0 {
		slices.SortStableFunc(order, func(a, b string) int { return extensions[b] - extensions[a] })
		var parts []string
		for _, extension := range order[:min(5, len(order))] {
			parts = append(parts, fmt.Sprintf("%d %s", extensions[extension], extension))
		}
		out.WriteString(" (" + strings.Join(parts, ", "))
		if len(order) > 5 {
			fmt.Fprintf(&out, ", +%d more", len(order)-5)
		}
		out.WriteString(")")
	}
	return out.String()
}

func searchList(input string) string {
	lines := strings.Split(input, "\n")
	var dirs groups
	total := 0
	for _, raw := range lines[1:] {
		path, ok := strings.CutPrefix(strings.TrimSpace(raw), "- ")
		if !ok {
			continue
		}
		total++
		dir, name := ".", path
		if index := strings.LastIndex(path, "/"); index >= 0 {
			dir, name = cmp.Or(path[:index], "/"), path[index+1:]
		}
		dirs.add(dir, name)
	}
	if total == 0 {
		return input
	}
	slices.Sort(dirs.keys)
	var out strings.Builder
	fmt.Fprintf(&out, "%s\n%d files in %d dirs:\n\n", lines[0], total, len(dirs.keys))
	for _, dir := range dirs.keys[:min(20, len(dirs.keys))] {
		names := dirs.values[dir]
		fmt.Fprintf(&out, "%s/ (%d):\n", dir, len(names))
		capped(&out, names, 10, "  %s\n", "  +%d\n")
		out.WriteString("\n")
	}
	if len(dirs.keys) > 20 {
		fmt.Fprintf(&out, "+%d more dirs\n", len(dirs.keys)-20)
	}
	return strings.TrimRight(out.String(), "\n")
}

// truncate keeps the head and tail of long output and notes how much was cut.
func truncate(note string) filter {
	return func(input string) string {
		lines := strings.Split(input, "\n")
		if len(lines) < truncateMin {
			return input
		}
		out := append(slices.Clone(lines[:truncateHead]), fmt.Sprintf("... +%d %s", len(lines)-truncateHead-truncateTail, note))
		return strings.Join(append(out, lines[len(lines)-truncateTail:]...), "\n")
	}
}

func tree(input string) string {
	var kept []string
	for line := range strings.SplitSeq(input, "\n") {
		if strings.Contains(line, "director") && strings.Contains(line, "file") {
			continue
		}
		if strings.TrimSpace(line) == "" && len(kept) == 0 {
			continue
		}
		kept = append(kept, line)
	}
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	if len(kept) > 200 {
		return strings.Join(kept[:200], "\n") + fmt.Sprintf("\n... +%d more lines", len(kept)-200)
	}
	return strings.Join(kept, "\n")
}
