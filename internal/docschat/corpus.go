package docschat

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var pageHeaderRe = regexp.MustCompile(`^# (.+) \((/docs[^)]*)\)$`)

const maxSelectedPages = 8

var stopWords = map[string]bool{
	"an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "by": true, "can": true, "do": true, "does": true,
	"for": true, "from": true, "how": true, "if": true, "in": true,
	"into": true, "is": true, "it": true, "my": true, "no": true,
	"of": true, "on": true, "or": true, "so": true, "that": true,
	"the": true, "this": true, "to": true, "up": true, "we": true,
	"what": true, "when": true, "where": true, "who": true, "why": true,
	"with": true, "you": true, "your": true, "about": true,
}

type Page struct {
	Title      string
	URL        string
	Content    string
	Bytes      int
	tf         map[string]int
	dl         int
	lowerTitle string
	lowerURL   string
	titleToks  map[string]bool
	urlToks    map[string]bool
}

func (p Page) formatted() string {
	if p.Content == "" {
		return fmt.Sprintf("# %s (%s)", p.Title, p.URL)
	}
	return fmt.Sprintf("# %s (%s)\n\n%s", p.Title, p.URL, p.Content)
}

type Corpus struct {
	Pages    []Page
	TOC      string
	ByURL    map[string]Page
	RawBytes int
	df       map[string]int
	avgdl    float64
}

func parseDocURL(raw string) (base, frag string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\r\n\t \\") {
		return "", "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.User != nil {
		return "", "", false
	}
	p := path.Clean(u.Path)
	if p != "/docs" && !strings.HasPrefix(p, "/docs/") {
		return "", "", false
	}
	return p, strings.TrimSpace(u.Fragment), true
}

func NormalizeDocURL(raw string) string {
	base, _, ok := parseDocURL(raw)
	if !ok {
		return ""
	}
	return base
}

func (c *Corpus) ResolveCitation(raw string) (normURL, fallbackTitle string, ok bool) {
	if c == nil {
		return "", "", false
	}
	base, frag, ok := parseDocURL(raw)
	if !ok {
		return "", "", false
	}
	page, exists := c.ByURL[base]
	if !exists {
		return "", "", false
	}
	if frag != "" {
		if strings.ContainsAny(frag, "\r\n\t <>\"'\\") {
			return "", "", false
		}
		return base + "#" + frag, page.Title, true
	}
	return base, page.Title, true
}

func LoadDir(dir string) (*Corpus, error) {
	fullRaw, err := os.ReadFile(filepath.Join(dir, "llms-full.txt"))
	if err != nil {
		return nil, fmt.Errorf("read llms-full.txt: %w", err)
	}
	pages := parsePages(string(fullRaw))
	if len(pages) == 0 {
		return nil, errors.New("llms-full.txt has no documentation pages")
	}
	df, avgdl, rawBytes := indexPages(pages)
	byURL := make(map[string]Page, len(pages))
	for _, p := range pages {
		byURL[p.URL] = p
	}
	toc := ""
	if tocRaw, err := os.ReadFile(filepath.Join(dir, "llms.txt")); err == nil {
		toc = strings.TrimSpace(string(tocRaw))
	}
	if toc == "" {
		toc = buildCompactTOC(pages)
	}
	return &Corpus{
		Pages:    pages,
		TOC:      toc,
		ByURL:    byURL,
		RawBytes: rawBytes,
		df:       df,
		avgdl:    avgdl,
	}, nil
}

func indexPages(pages []Page) (df map[string]int, avgdl float64, rawBytes int) {
	df = make(map[string]int)
	totalLen := 0
	for i := range pages {
		p := &pages[i]
		p.Bytes = len(p.formatted())
		rawBytes += p.Bytes
		p.lowerTitle = strings.ToLower(p.Title)
		p.lowerURL = strings.ToLower(p.URL)
		p.titleToks = toSet(tokenize(p.Title))
		p.urlToks = toSet(tokenize(p.URL))
		toks := tokenize(p.Title + " " + p.URL + " " + p.Content)
		p.dl = len(toks)
		totalLen += p.dl
		tf := make(map[string]int, len(toks))
		for _, tok := range toks {
			tf[tok]++
		}
		p.tf = tf
		for tok := range tf {
			df[tok]++
		}
	}
	if len(pages) > 0 {
		avgdl = float64(totalLen) / float64(len(pages))
	}
	if avgdl < 1 {
		avgdl = 1
	}
	return df, avgdl, rawBytes
}

func fenceDelimiter(line string) (ch byte, length int, ok bool) {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	first := trimmed[0]
	if first != '`' && first != '~' {
		return 0, 0, false
	}
	count := 0
	for count < len(trimmed) && trimmed[count] == first {
		count++
	}
	if count < 3 {
		return 0, 0, false
	}
	return first, count, true
}

func closesFence(line string, fenceChar byte, fenceLen int) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < fenceLen {
		return false
	}
	for i := range len(trimmed) {
		if trimmed[i] != fenceChar {
			return false
		}
	}
	return true
}

func parsePages(raw string) []Page {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	var pages []Page
	var curTitle, curURL string
	var bodyLines []string
	var inFence bool
	var fenceChar byte
	var fenceLen int
	flush := func() {
		if curURL == "" {
			return
		}
		content := strings.TrimSpace(strings.Join(bodyLines, "\n"))
		pages = append(pages, Page{
			Title:   curTitle,
			URL:     curURL,
			Content: content,
			Bytes:   len(Page{Title: curTitle, URL: curURL, Content: content}.formatted()),
		})
	}
	for _, line := range lines {
		if !inFence {
			if m := pageHeaderRe.FindStringSubmatch(line); m != nil {
				if u := NormalizeDocURL(m[2]); u != "" {
					flush()
					curTitle = strings.TrimSpace(m[1])
					curURL = u
					bodyLines = nil
					continue
				}
			}
		}
		if curURL == "" {
			continue
		}
		if inFence {
			if closesFence(line, fenceChar, fenceLen) {
				inFence = false
			}
		} else if ch, length, ok := fenceDelimiter(line); ok {
			inFence = true
			fenceChar = ch
			fenceLen = length
		}
		bodyLines = append(bodyLines, line)
	}
	flush()
	return pages
}

func buildCompactTOC(pages []Page) string {
	var b strings.Builder
	for i, p := range pages {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "- [%s](%s)", p.Title, p.URL)
	}
	return b.String()
}

func (c *Corpus) SelectContext(question, currentPage string, history []Turn, maxBytes int) []Page {
	if c == nil || len(c.Pages) == 0 {
		return nil
	}
	normCurrent := NormalizeDocURL(currentPage)
	curPage, hasCurrent := c.ByURL[normCurrent]

	if maxBytes <= 0 || c.RawBytes <= maxBytes {
		if !hasCurrent {
			return slices.Clone(c.Pages)
		}
		out := make([]Page, 0, len(c.Pages))
		out = append(out, curPage)
		for _, p := range c.Pages {
			if p.URL != curPage.URL {
				out = append(out, p)
			}
		}
		return out
	}

	qTokens := tokenize(question)
	queryWeights := make(map[string]float64, len(qTokens)+16)
	for _, tok := range qTokens {
		queryWeights[tok] += 1.0
	}
	userTurnsUsed := 0
	for i := len(history) - 1; i >= 0 && userTurnsUsed < 2; i-- {
		if history[i].Role != RoleUser {
			continue
		}
		userTurnsUsed++
		for _, tok := range tokenize(history[i].Content) {
			queryWeights[tok] += 0.35
		}
	}

	scores := c.scorePages(queryWeights, strings.ToLower(strings.TrimSpace(question)), qTokens)

	type ranked struct {
		idx   int
		page  Page
		score float64
	}
	candidates := make([]ranked, 0, len(c.Pages))
	maxScore := 0.0
	for i, p := range c.Pages {
		if scores[i] > maxScore {
			maxScore = scores[i]
		}
		if hasCurrent && p.URL == curPage.URL {
			continue
		}
		candidates = append(candidates, ranked{idx: i, page: p, score: scores[i]})
	}

	if maxScore <= 0 && !hasCurrent {
		if root, ok := c.ByURL["/docs"]; ok {
			return []Page{root}
		}
		return []Page{c.Pages[0]}
	}

	slices.SortFunc(candidates, func(a, b ranked) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.idx, b.idx)
	})

	selected := make([]Page, 0, maxSelectedPages)
	usedBytes := 0
	if hasCurrent {
		selected = append(selected, curPage)
		usedBytes += curPage.Bytes
	}

	for _, cand := range candidates {
		if cand.score <= 0 || len(selected) >= maxSelectedPages {
			break
		}
		if len(selected) > 0 && usedBytes+cand.page.Bytes > maxBytes {
			continue
		}
		selected = append(selected, cand.page)
		usedBytes += cand.page.Bytes
	}
	return selected
}

func (c *Corpus) scorePages(queryWeights map[string]float64, lowerQuery string, qTokens []string) []float64 {
	n := len(c.Pages)
	scores := make([]float64, n)
	if n == 0 || len(queryWeights) == 0 {
		return scores
	}

	const k1 = 1.5
	const b = 0.75

	uniqQ := make([]string, 0, len(qTokens))
	seenQ := toSet(qTokens)
	for tok := range seenQ {
		uniqQ = append(uniqQ, tok)
	}
	avgdl := c.avgdl
	if avgdl < 1 {
		avgdl = 1
	}

	for i, p := range c.Pages {
		score := 0.0
		for term, weight := range queryWeights {
			termDF := c.df[term]
			if termDF == 0 {
				continue
			}
			tf := float64(p.tf[term])
			if tf == 0 {
				continue
			}
			idf := math.Log(1 + (float64(n)-float64(termDF)+0.5)/(float64(termDF)+0.5))
			denom := tf + k1*(1-b+b*float64(p.dl)/avgdl)
			score += weight * idf * (tf * (k1 + 1)) / denom
		}

		for _, tok := range uniqQ {
			if p.titleToks[tok] {
				score += 3.0
			} else if strings.Contains(p.lowerTitle, tok) {
				score += 1.5
			}
			if p.urlToks[tok] {
				score += 2.5
			} else if strings.Contains(p.lowerURL, tok) {
				score += 1.0
			}
		}
		if len(lowerQuery) >= 3 && (strings.Contains(p.lowerTitle, lowerQuery) || strings.Contains(p.lowerURL, lowerQuery)) {
			score += 5.0
		}
		scores[i] = score
	}
	return scores
}

func tokenize(text string) []string {
	lower := strings.ToLower(text)
	var tokens []string
	start := -1
	for i := 0; i <= len(lower); i++ {
		isAlnum := i < len(lower) && ((lower[i] >= 'a' && lower[i] <= 'z') || (lower[i] >= '0' && lower[i] <= '9'))
		if isAlnum {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			tok := lower[start:i]
			if len(tok) >= 2 && !stopWords[tok] {
				tokens = append(tokens, tok)
			}
			start = -1
		}
	}
	return tokens
}

func toSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}
