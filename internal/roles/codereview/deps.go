package codereview

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var pep503Sep = regexp.MustCompile(`[-_.]+`)

func pep503(name string) string {
	return strings.ToLower(pep503Sep.ReplaceAllString(strings.TrimSpace(name), "-"))
}

func inventedDependencies(in Input, commit string) ([]Finding, error) {
	out, err := gitio.Run(in.Worktree, "diff", "--name-only", "--no-renames", "-z", in.Base, commit)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var manifests []string
	addManifest := func(m string) {
		if !seen[m] {
			seen[m] = true
			manifests = append(manifests, m)
		}
	}
	for p := range strings.SplitSeq(out, "\x00") {
		if p == "" {
			continue
		}
		parts := strings.Split(p, "/")
		for i, seg := range parts {
			switch seg {
			case "package.json", "go.mod", "Cargo.toml", "pyproject.toml":
				addManifest(path.Join(parts[:i+1]...))
			default:
				if mName, ok := lockfileManifest[seg]; ok && mName != "Pipfile" {
					dirPrefix := path.Join(parts[:i]...)
					addManifest(path.Join(dirPrefix, mName))
				}
			}
		}
	}
	slices.Sort(manifests)
	var findings []Finding
	for _, m := range manifests {
		fs, err := checkManifestDeps(in.Worktree, in.Base, commit, m)
		if err != nil {
			return nil, err
		}
		findings = append(findings, fs...)
	}
	return findings, nil
}

func checkManifestDeps(dir, base, commit, manifest string) ([]Finding, error) {
	readAt := func(rev, rel string) ([]byte, error) {
		b, err := gitio.Exec.FileAt(dir, rev, rel)
		if err != nil {
			return nil, fmt.Errorf("%s at %.12s: %w", rel, rev, err)
		}
		return b, nil
	}
	readLock := func(name string) ([]byte, string, error) {
		mDir := path.Dir(manifest)
		rel := path.Join(mDir, name)
		b, err := readAt(commit, rel)
		if err != nil {
			return nil, rel, err
		}
		if b != nil {
			return b, rel, nil
		}
		if mDir != "." {
			b, err := readAt(commit, name)
			if err != nil {
				return nil, name, err
			}
			return b, name, nil
		}
		return nil, rel, nil
	}
	baseRaw, err := readAt(base, manifest)
	if err != nil {
		return nil, err
	}
	headRaw, err := readAt(commit, manifest)
	if err != nil {
		return nil, err
	}
	if headRaw == nil {
		return nil, nil
	}
	var before, after, resolved map[string]bool
	var lockLabel string
	switch path.Base(manifest) {
	case "package.json":
		if baseRaw != nil {
			if before, err = parsePackageJSON(baseRaw); err != nil {
				return nil, fmt.Errorf("%s at %.12s: %w", manifest, base, err)
			}
		}
		if after, err = parsePackageJSON(headRaw); err != nil {
			return nil, fmt.Errorf("%s at %.12s: %w", manifest, commit, err)
		}
		if resolved, err = jsResolvedDeps(commit, readLock); err != nil {
			return nil, err
		}
		lockLabel = "the JS lockfile (package-lock.json, npm-shrinkwrap.json, pnpm-lock.yaml, yarn.lock, or bun.lock)"
	case "go.mod":
		before, _, _ = parseGoMod(baseRaw)
		var localRep map[string]bool
		var modRep map[string]string
		after, localRep, modRep = parseGoMod(headRaw)
		for m := range localRep {
			delete(after, m)
		}
		sumRaw, _, err := readLock("go.sum")
		if err != nil {
			return nil, err
		}
		sum := parseGoSum(sumRaw)
		resolved = map[string]bool{}
		for m := range after {
			if sum[m] || (modRep[m] != "" && sum[modRep[m]]) {
				resolved[m] = true
			}
		}
		lockLabel = "go.sum"
	case "Cargo.toml":
		before = parseCargoToml(baseRaw)
		after = parseCargoToml(headRaw)
		cargoRaw, _, err := readLock("Cargo.lock")
		if err != nil {
			return nil, err
		}
		resolved = parseTOMLPackageLock(cargoRaw, false)
		lockLabel = "Cargo.lock"
	case "pyproject.toml":
		hasLock := false
		resolved = map[string]bool{}
		for _, lockName := range []string{"uv.lock", "poetry.lock", "pdm.lock"} {
			raw, _, err := readLock(lockName)
			if err != nil {
				return nil, err
			}
			if raw != nil {
				hasLock = true
				for k := range parseTOMLPackageLock(raw, true) {
					resolved[k] = true
				}
			}
		}
		if !hasLock {
			return nil, nil
		}
		before = parsePyprojectToml(baseRaw)
		after = parsePyprojectToml(headRaw)
		lockLabel = "the Python lockfile (uv.lock, poetry.lock, or pdm.lock)"
	}
	var added []string
	for name := range after {
		if !before[name] && !resolved[name] {
			added = append(added, name)
		}
	}
	slices.Sort(added)
	var findings []Finding
	for _, name := range added {
		idKey := name
		if manifest != "package.json" {
			idKey = manifest + "\x00" + name
		}
		findings = append(findings, Finding{
			ID:       "cr-invented-dependency-" + store.SHA256([]byte(idKey))[:8],
			Axis:     "script",
			Rule:     "invented-dependency",
			Severity: record.Blocking,
			Path:     manifest,
			What:     fmt.Sprintf("The new dependency %q in %s.", name, manifest),
			Problem:  fmt.Sprintf("%s does not pin or resolve it, so the dependency is unpinned or unmatched and may not exist.", lockLabel),
			Fix:      fmt.Sprintf("Remove it, or install a real package and let the package manager record it in %s.", lockLabel),
			Skip:     "The next clean install fails, or resolves whatever later claims that name.",
		})
	}
	return findings, nil
}

func parsePackageJSON(raw []byte) (map[string]bool, error) {
	var m struct {
		Dependencies, DevDependencies, PeerDependencies, OptionalDependencies map[string]string
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, group := range []map[string]string{m.Dependencies, m.DevDependencies, m.PeerDependencies, m.OptionalDependencies} {
		for name := range group {
			names[name] = true
		}
	}
	return names, nil
}

func jsResolvedDeps(commit string, readLock func(string) ([]byte, string, error)) (map[string]bool, error) {
	out := map[string]bool{}
	for _, npmLock := range []string{"package-lock.json", "npm-shrinkwrap.json"} {
		raw, lockPath, err := readLock(npmLock)
		if err != nil {
			return nil, err
		}
		if raw != nil {
			var doc struct {
				Packages     map[string]json.RawMessage `json:"packages"`
				Dependencies map[string]json.RawMessage `json:"dependencies"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				return nil, fmt.Errorf("%s at %.12s: %w", lockPath, commit, err)
			}
			for k := range doc.Packages {
				if idx := strings.LastIndex(k, "node_modules/"); idx >= 0 {
					if name := k[idx+len("node_modules/"):]; name != "" {
						out[name] = true
					}
				}
			}
			for k := range doc.Dependencies {
				out[k] = true
			}
		}
	}
	if raw, _, err := readLock("pnpm-lock.yaml"); err != nil {
		return nil, err
	} else if raw != nil {
		parsePnpmLock(raw, out)
	}
	if raw, _, err := readLock("yarn.lock"); err != nil {
		return nil, err
	} else if raw != nil {
		parseYarnLock(raw, out)
	}
	if raw, _, err := readLock("bun.lock"); err != nil {
		return nil, err
	} else if raw != nil {
		parseBunLock(raw, out)
	}
	return out, nil
}

func extractPkgNameBeforeAt(spec string) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	if strings.HasPrefix(spec, "@") {
		if idx := strings.IndexByte(spec[1:], '@'); idx >= 0 {
			return spec[:1+idx]
		}
		return ""
	}
	if idx := strings.IndexByte(spec, '@'); idx >= 0 {
		return spec[:idx]
	}
	return ""
}

func unquoteYAMLKey(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		return s[1 : len(s)-1]
	}
	return s
}

func stripYAMLComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
		} else if c == '#' {
			return line[:i]
		}
	}
	return line
}

func cutYAMLKey(line string) (string, bool) {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if c == ':' && (i+1 == len(line) || line[i+1] == ' ' || line[i+1] == '\t') {
			return unquoteYAMLKey(line[:i]), true
		}
	}
	return "", false
}

func parsePnpmLock(raw []byte, out map[string]bool) {
	section := ""
	inImporterDeps := false
	for line := range strings.SplitSeq(string(raw), "\n") {
		clean := strings.TrimRight(stripYAMLComment(strings.TrimSuffix(line, "\r")), " \t")
		trimmed := strings.TrimSpace(clean)
		if trimmed == "" {
			continue
		}
		indent := len(clean) - len(strings.TrimLeft(clean, " "))
		key, hasColon := cutYAMLKey(trimmed)
		if !hasColon {
			continue
		}
		switch {
		case indent == 0:
			section = key
			inImporterDeps = false
		case section == "packages" && indent == 2:
			if name := extractPnpmPackageName(key); name != "" {
				out[name] = true
			}
		case section == "importers" && indent == 2:
			inImporterDeps = false
		case section == "importers" && indent == 4:
			inImporterDeps = isJSDepGroup(key)
		case section == "importers" && indent == 6 && inImporterDeps:
			if key != "" {
				out[key] = true
			}
		case isJSDepGroup(section) && indent == 2:
			if key != "" {
				out[key] = true
			}
		}
	}
}

func isJSDepGroup(key string) bool {
	switch key {
	case "dependencies", "devDependencies", "optionalDependencies", "peerDependencies":
		return true
	}
	return false
}

func extractPnpmPackageName(key string) string {
	key = strings.TrimPrefix(key, "/")
	if key == "" {
		return ""
	}
	if strings.HasPrefix(key, "@") {
		slash := strings.IndexByte(key, '/')
		if slash < 0 || slash+1 >= len(key) {
			return ""
		}
		rest := key[slash+1:]
		if end := strings.IndexAny(rest, "@/("); end >= 0 {
			return key[:slash+1+end]
		}
		return key
	}
	if end := strings.IndexAny(key, "@/("); end >= 0 {
		return key[:end]
	}
	return key
}

func parseYarnLock(raw []byte, out map[string]bool) {
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || line[0] == ' ' || line[0] == '\t' || strings.HasPrefix(line, "#") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		header, ok := strings.CutSuffix(trimmed, ":")
		if !ok || header == "__metadata" {
			continue
		}
		for part := range strings.SplitSeq(header, ",") {
			if name := extractPkgNameBeforeAt(unquoteYAMLKey(part)); name != "" {
				out[name] = true
			}
		}
	}
}

func parseBunLock(raw []byte, out map[string]bool) {
	clean := stripJSONC(raw)
	var doc struct {
		Packages map[string]json.RawMessage `json:"packages"`
	}
	if json.Unmarshal(clean, &doc) != nil {
		return
	}
	for k, v := range doc.Packages {
		if strings.HasPrefix(k, "@") && strings.Count(k, "/") == 1 {
			out[k] = true
		} else if !strings.Contains(k, "/") && k != "" {
			out[k] = true
		}
		var arr []json.RawMessage
		if json.Unmarshal(v, &arr) == nil && len(arr) > 0 {
			var spec string
			if json.Unmarshal(arr[0], &spec) == nil {
				if name := extractPkgNameBeforeAt(spec); name != "" {
					out[name] = true
				}
			}
		}
	}
}

func stripJSONC(src []byte) []byte {
	noComments := make([]byte, 0, len(src))
	inString := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inString {
			noComments = append(noComments, c)
			if c == '\\' && i+1 < len(src) {
				i++
				noComments = append(noComments, src[i])
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			noComments = append(noComments, c)
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				noComments = append(noComments, '\n')
			}
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		noComments = append(noComments, c)
	}
	out := make([]byte, 0, len(noComments))
	inString = false
	for i := 0; i < len(noComments); i++ {
		c := noComments[i]
		if inString {
			out = append(out, c)
			if c == '\\' && i+1 < len(noComments) {
				i++
				out = append(out, noComments[i])
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\n' || noComments[j] == '\r') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func parseGoMod(raw []byte) (map[string]bool, map[string]bool, map[string]string) {
	reqs := map[string]bool{}
	localRep := map[string]bool{}
	modRep := map[string]string{}
	if raw == nil {
		return reqs, localRep, modRep
	}
	block := ""
	for line := range strings.SplitSeq(string(raw), "\n") {
		clean := stripGoModComment(line)
		fields := splitGoModFields(clean)
		if len(fields) == 0 {
			continue
		}
		if block != "" {
			if fields[0] == ")" {
				block = ""
				continue
			}
			recordGoModLine(block, fields, reqs, localRep, modRep)
			continue
		}
		switch fields[0] {
		case "require", "replace":
			if len(fields) == 2 && fields[1] == "(" {
				block = fields[0]
				continue
			}
			if len(fields) > 1 {
				recordGoModLine(fields[0], fields[1:], reqs, localRep, modRep)
			}
		}
	}
	return reqs, localRep, modRep
}

func recordGoModLine(kind string, fields []string, reqs, localRep map[string]bool, modRep map[string]string) {
	if kind == "require" {
		if len(fields) >= 1 && fields[0] != "(" && fields[0] != ")" {
			reqs[fields[0]] = true
		}
		return
	}
	arrow := slices.Index(fields, "=>")
	if arrow <= 0 || arrow+1 >= len(fields) {
		return
	}
	oldMod := fields[0]
	rhs := fields[arrow+1:]
	if len(rhs) == 1 {
		localRep[oldMod] = true
		return
	}
	modRep[oldMod] = rhs[0]
}

func stripGoModComment(line string) string {
	inQuote := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote {
			if c == '\\' {
				i++
			} else if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			inQuote = true
		} else if c == '/' && i+1 < len(line) && line[i+1] == '/' {
			return line[:i]
		}
	}
	return line
}

func splitGoModFields(line string) []string {
	var fields []string
	for i := 0; i < len(line); {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t' || line[i] == '\r') {
			i++
		}
		if i >= len(line) {
			break
		}
		if line[i] == '"' {
			i++
			var b strings.Builder
			for i < len(line) && line[i] != '"' {
				if line[i] == '\\' && i+1 < len(line) {
					i++
				}
				b.WriteByte(line[i])
				i++
			}
			if i < len(line) {
				i++
			}
			fields = append(fields, b.String())
			continue
		}
		start := i
		for i < len(line) && line[i] != ' ' && line[i] != '\t' && line[i] != '\r' {
			i++
		}
		fields = append(fields, line[start:i])
	}
	return fields
}

func parseGoSum(raw []byte) map[string]bool {
	out := map[string]bool{}
	if raw == nil {
		return out
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			out[fields[0]] = true
		}
	}
	return out
}

type tomlStmt struct {
	section      []string
	isArrayTable bool
	key          []string
	str          string
	list         []string
	inline       map[string]string
}

func parseTOML(raw []byte) []tomlStmt {
	if raw == nil {
		return nil
	}
	s := string(raw)
	var stmts []tomlStmt
	var curSection []string
	var curArray bool
	for i := 0; i < len(s); {
		i = skipTOMLSpaceAndComments(s, i)
		if i >= len(s) {
			break
		}
		if s[i] == '[' {
			isArr := i+1 < len(s) && s[i+1] == '['
			start := i + 1
			if isArr {
				start++
			}
			end := findTOMLHeaderEnd(s, start)
			curSection = splitTOMLKey(s[start:end])
			curArray = isArr
			i = end + 1
			if isArr && i < len(s) && s[i] == ']' {
				i++
			}
			continue
		}
		keyEnd := findTOMLEquals(s, i)
		if keyEnd < 0 {
			i = skipToNextTOMLLine(s, i)
			continue
		}
		key := splitTOMLKey(s[i:keyEnd])
		valStart := skipTOMLInlineSpace(s, keyEnd+1)
		str, list, inline, next := readTOMLValue(s, valStart)
		stmts = append(stmts, tomlStmt{section: curSection, isArrayTable: curArray, key: key, str: str, list: list, inline: inline})
		i = next
	}
	return stmts
}

func skipTOMLSpaceAndComments(s string, i int) int {
	for i < len(s) {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
			i++
		case '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		default:
			return i
		}
	}
	return i
}

func skipTOMLInlineSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func skipToNextTOMLLine(s string, i int) int {
	for i < len(s) && s[i] != '\n' {
		i++
	}
	return i
}

func findTOMLHeaderEnd(s string, i int) int {
	var quote byte
	for i < len(s) {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(s) {
				i += 2
				continue
			}
			if c == quote {
				quote = 0
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
		} else if c == ']' || c == '\n' {
			return i
		}
		i++
	}
	return len(s)
}

func findTOMLEquals(s string, i int) int {
	var quote byte
	for j := i; j < len(s); j++ {
		c := s[j]
		if quote != 0 {
			if c == '\\' && quote == '"' && j+1 < len(s) {
				j++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '=':
			return j
		case '\n', '#':
			return -1
		}
	}
	return -1
}

func splitTOMLKey(raw string) []string {
	var parts []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(raw) {
				i++
				cur.WriteByte(raw[i])
				continue
			}
			if c == quote {
				quote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '.':
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if last := strings.TrimSpace(cur.String()); last != "" || len(parts) > 0 {
		parts = append(parts, last)
	}
	return parts
}

func readTOMLString(s string, i int) (string, int, bool) {
	if i >= len(s) || (s[i] != '"' && s[i] != '\'') {
		return "", i, false
	}
	q := s[i]
	triple := i+2 < len(s) && s[i+1] == q && s[i+2] == q
	var b strings.Builder
	if triple {
		i += 3
		if i < len(s) && s[i] == '\r' {
			i++
		}
		if i < len(s) && s[i] == '\n' {
			i++
		}
		delim := strings.Repeat(string(q), 3)
		for i < len(s) {
			if strings.HasPrefix(s[i:], delim) {
				return b.String(), i + 3, true
			}
			if q == '"' && s[i] == '\\' && i+1 < len(s) {
				i++
				b.WriteByte(s[i])
				i++
				continue
			}
			b.WriteByte(s[i])
			i++
		}
		return b.String(), i, true
	}
	i++
	for i < len(s) && s[i] != '\n' {
		if q == '"' && s[i] == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(s[i])
			i++
			continue
		}
		if s[i] == q {
			return b.String(), i + 1, true
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), i, true
}

func readTOMLValue(s string, i int) (string, []string, map[string]string, int) {
	if i >= len(s) {
		return "", nil, nil, i
	}
	if str, next, ok := readTOMLString(s, i); ok {
		return str, nil, nil, skipToNextTOMLLine(s, next)
	}
	if s[i] == '[' {
		var items []string
		depth := 1
		i++
		for i < len(s) && depth > 0 {
			i = skipTOMLSpaceAndComments(s, i)
			if i >= len(s) {
				break
			}
			if str, next, ok := readTOMLString(s, i); ok {
				if depth == 1 {
					items = append(items, str)
				}
				i = next
				continue
			}
			switch s[i] {
			case '[':
				depth++
			case ']':
				depth--
			case '{':
				_, next := readTOMLInlineVal(s, i)
				i = next
				continue
			}
			i++
		}
		return "", items, nil, skipToNextTOMLLine(s, i)
	}
	if s[i] == '{' {
		fields := map[string]string{}
		depth := 1
		i++
		for i < len(s) && depth > 0 {
			i = skipTOMLSpaceAndComments(s, i)
			if i >= len(s) {
				break
			}
			if s[i] == '}' {
				depth--
				i++
				break
			}
			if s[i] == ',' {
				i++
				continue
			}
			eq := findTOMLEqualsInBrace(s, i)
			if eq < 0 {
				i++
				continue
			}
			k := strings.Join(splitTOMLKey(s[i:eq]), ".")
			vStart := skipTOMLSpaceAndComments(s, eq+1)
			vStr, next := readTOMLInlineVal(s, vStart)
			if k != "" {
				fields[k] = vStr
			}
			i = next
		}
		return "", nil, fields, skipToNextTOMLLine(s, i)
	}
	start := i
	for i < len(s) && s[i] != '\n' && s[i] != '#' {
		i++
	}
	return strings.TrimSpace(s[start:i]), nil, nil, i
}

func findTOMLEqualsInBrace(s string, i int) int {
	var quote byte
	for j := i; j < len(s); j++ {
		c := s[j]
		if quote != 0 {
			if c == '\\' && quote == '"' && j+1 < len(s) {
				j++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '=':
			return j
		case ',', '}', '\n', '#':
			return -1
		}
	}
	return -1
}

func readTOMLInlineVal(s string, i int) (string, int) {
	if i >= len(s) {
		return "", i
	}
	if str, next, ok := readTOMLString(s, i); ok {
		return str, next
	}
	if s[i] == '[' || s[i] == '{' {
		open, closeCh := s[i], byte(']')
		if open == '{' {
			closeCh = '}'
		}
		depth, start := 1, i
		i++
		for i < len(s) && depth > 0 {
			if _, next, ok := readTOMLString(s, i); ok {
				i = next
				continue
			}
			if s[i] == open {
				depth++
			} else if s[i] == closeCh {
				depth--
			}
			i++
		}
		return s[start:i], i
	}
	start := i
	for i < len(s) && s[i] != ',' && s[i] != '}' && s[i] != '#' && s[i] != '\n' {
		i++
	}
	return strings.TrimSpace(s[start:i]), i
}

func parseTOMLPackageLock(raw []byte, normalizePEP503 bool) map[string]bool {
	out := map[string]bool{}
	for _, st := range parseTOML(raw) {
		if st.isArrayTable && len(st.section) == 1 && st.section[0] == "package" && len(st.key) == 1 && st.key[0] == "name" && st.str != "" {
			name := st.str
			if normalizePEP503 {
				name = pep503(name)
			}
			out[name] = true
		}
	}
	return out
}

func isCargoDepTable(kind string) bool {
	return kind == "dependencies" || kind == "dev-dependencies" || kind == "build-dependencies"
}

func parseCargoToml(raw []byte) map[string]bool {
	type cargoDep struct {
		pkg    string
		isPath bool
	}
	deps := map[string]*cargoDep{}
	ensure := func(alias string) *cargoDep {
		if d := deps[alias]; d != nil {
			return d
		}
		d := &cargoDep{pkg: alias}
		deps[alias] = d
		return d
	}
	for _, st := range parseTOML(raw) {
		if st.isArrayTable {
			continue
		}
		var tableAlias string
		inDepTable := false
		switch {
		case len(st.section) == 1 && isCargoDepTable(st.section[0]):
			inDepTable = true
		case len(st.section) == 2 && st.section[0] == "workspace" && st.section[1] == "dependencies":
			inDepTable = true
		case len(st.section) == 3 && st.section[0] == "target" && isCargoDepTable(st.section[2]):
			inDepTable = true
		case len(st.section) == 2 && isCargoDepTable(st.section[0]):
			tableAlias = st.section[1]
		case len(st.section) == 3 && st.section[0] == "workspace" && st.section[1] == "dependencies":
			tableAlias = st.section[2]
		case len(st.section) == 4 && st.section[0] == "target" && isCargoDepTable(st.section[2]):
			tableAlias = st.section[3]
		default:
			continue
		}
		if tableAlias != "" && len(st.key) >= 1 {
			d := ensure(tableAlias)
			if st.key[0] == "path" {
				d.isPath = true
			} else if st.key[0] == "package" && st.str != "" {
				d.pkg = st.str
			}
			continue
		}
		if inDepTable && len(st.key) >= 1 {
			d := ensure(st.key[0])
			if len(st.key) >= 2 {
				if st.key[1] == "path" {
					d.isPath = true
				} else if st.key[1] == "package" && st.str != "" {
					d.pkg = st.str
				}
				continue
			}
			if st.inline != nil {
				if _, ok := st.inline["path"]; ok {
					d.isPath = true
				}
				if p := st.inline["package"]; p != "" {
					d.pkg = p
				}
			}
		}
	}
	out := map[string]bool{}
	for _, d := range deps {
		if !d.isPath && d.pkg != "" {
			out[d.pkg] = true
		}
	}
	return out
}

func parsePyprojectToml(raw []byte) map[string]bool {
	out := map[string]bool{}
	type poetryDep struct {
		isPath bool
	}
	poetry := map[string]*poetryDep{}
	ensurePoetry := func(name string) *poetryDep {
		norm := pep503(name)
		if d := poetry[norm]; d != nil {
			return d
		}
		d := &poetryDep{}
		poetry[norm] = d
		return d
	}
	for _, st := range parseTOML(raw) {
		if st.isArrayTable {
			continue
		}
		sec := strings.Join(st.section, ".")
		switch {
		case sec == "project" && len(st.key) == 1 && st.key[0] == "dependencies":
			for _, item := range st.list {
				if name, ok := pep508Name(item); ok {
					out[name] = true
				}
			}
		case sec == "project.optional-dependencies" || sec == "dependency-groups" || sec == "tool.pdm.dev-dependencies":
			for _, item := range st.list {
				if name, ok := pep508Name(item); ok {
					out[name] = true
				}
			}
		case sec == "tool.poetry.dependencies" || sec == "tool.poetry.dev-dependencies" || isPoetryGroupDeps(st.section):
			if len(st.key) == 0 || strings.EqualFold(st.key[0], "python") {
				continue
			}
			d := ensurePoetry(st.key[0])
			if len(st.key) >= 2 && st.key[1] == "path" {
				d.isPath = true
			} else if st.inline != nil {
				if _, ok := st.inline["path"]; ok {
					d.isPath = true
				}
			}
		case isPoetryDepSubtable(st.section):
			alias := st.section[len(st.section)-1]
			if strings.EqualFold(alias, "python") {
				continue
			}
			d := ensurePoetry(alias)
			if len(st.key) >= 1 && st.key[0] == "path" {
				d.isPath = true
			}
		}
	}
	for name, d := range poetry {
		if !d.isPath && name != "" {
			out[name] = true
		}
	}
	return out
}

func isPoetryGroupDeps(sec []string) bool {
	return len(sec) == 5 && sec[0] == "tool" && sec[1] == "poetry" && sec[2] == "group" && sec[4] == "dependencies"
}

func isPoetryDepSubtable(sec []string) bool {
	if len(sec) == 4 && sec[0] == "tool" && sec[1] == "poetry" && (sec[2] == "dependencies" || sec[2] == "dev-dependencies") {
		return true
	}
	return len(sec) == 6 && sec[0] == "tool" && sec[1] == "poetry" && sec[2] == "group" && sec[4] == "dependencies"
}

func pep508Name(spec string) (string, bool) {
	main, _, _ := strings.Cut(spec, ";")
	main = strings.TrimSpace(main)
	if main == "" || strings.HasPrefix(main, "-") {
		return "", false
	}
	if _, url, hasAt := strings.Cut(main, "@"); hasAt {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(url)), "file:") {
			return "", false
		}
	}
	end := 0
	for end < len(main) {
		c := main[end]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			end++
			continue
		}
		break
	}
	if end == 0 {
		return "", false
	}
	return pep503(main[:end]), true
}
