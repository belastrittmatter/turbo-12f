package ghrepo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

const (
	// MaxLanguages is how many languages are reported per repository.
	MaxLanguages = 4

	languageBatchSize   = 40
	languageConcurrency = 4
	languageCacheLimit  = 4096
)

// Language is one entry of a repository's language breakdown. Share is the
// fraction (0..1) of the repository's bytes written in that language; the
// shares of the top languages do not sum to 1 when smaller ones are omitted.
type Language struct {
	Name  string  `json:"name"`
	Color string  `json:"color,omitempty"`
	Share float64 `json:"share"`
}

var languageCache = struct {
	sync.Mutex
	byKey map[string][]Language
}{byKey: map[string][]Language{}}

func languageKey(r Repo) string {
	return strings.ToLower(r.FullName) + "@" + r.PushedAt
}

func cachedLanguages(key string) ([]Language, bool) {
	languageCache.Lock()
	defer languageCache.Unlock()
	langs, ok := languageCache.byKey[key]
	return langs, ok
}

func storeLanguages(entries map[string][]Language) {
	languageCache.Lock()
	defer languageCache.Unlock()
	if len(languageCache.byKey)+len(entries) > languageCacheLimit {
		languageCache.byKey = map[string][]Language{}
	}
	for k, v := range entries {
		languageCache.byKey[k] = v
	}
}

// WithLanguages fills Repo.Languages (top MaxLanguages by size, GitHub
// linguist colors) using one batched GraphQL request per languageBatchSize
// repositories. Results are cached per repository and push time, so a repo is
// only re-queried after it changes. It is best effort: repositories whose
// breakdown cannot be fetched are returned without languages.
func WithLanguages(ctx context.Context, run RunFunc, repos []Repo) []Repo {
	if run == nil {
		run = OSRun
	}
	pending := make([]int, 0, len(repos))
	for i := range repos {
		r := repos[i]
		if !validPart(r.Owner) || !validPart(r.Name) {
			continue
		}
		if langs, ok := cachedLanguages(languageKey(r)); ok {
			repos[i].Languages = langs
			continue
		}
		pending = append(pending, i)
	}

	sem := make(chan struct{}, languageConcurrency)
	var wg sync.WaitGroup
	for start := 0; start < len(pending); start += languageBatchSize {
		batch := pending[start:min(start+languageBatchSize, len(pending))]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			fetched, err := fetchLanguages(ctx, run, repos, batch)
			if err != nil {
				return
			}
			entries := make(map[string][]Language, len(batch))
			for _, idx := range batch {
				langs, ok := fetched[idx]
				if !ok {
					continue
				}
				entries[languageKey(repos[idx])] = langs
			}
			storeLanguages(entries)
			for idx, langs := range fetched {
				repos[idx].Languages = langs
			}
		}()
	}
	wg.Wait()
	return repos
}

type languageEdges struct {
	TotalSize int64 `json:"totalSize"`
	Edges     []struct {
		Size int64 `json:"size"`
		Node struct {
			Name  string `json:"name"`
			Color string `json:"color"`
		} `json:"node"`
	} `json:"edges"`
}

// fetchLanguages queries the repositories at the given indexes. The returned
// map is keyed by index into repos and omits repositories GitHub did not
// answer for (for example ones the token cannot see anymore). It only reads repos.
func fetchLanguages(ctx context.Context, run RunFunc, repos []Repo, batch []int) (map[int][]Language, error) {
	var q strings.Builder
	q.WriteString("query{")
	for n, idx := range batch {
		// Owner and Name were validated by validPart, so they cannot break out of the string literal.
		fmt.Fprintf(&q, `r%d:repository(owner:%q,name:%q){languages(first:%d,orderBy:{field:SIZE,direction:DESC}){totalSize edges{size node{name color}}}}`,
			n, repos[idx].Owner, repos[idx].Name, MaxLanguages)
	}
	q.WriteString("}")

	stdout, stderr, err := run(ctx, "api", "graphql", "-f", "query="+q.String())
	var resp struct {
		Data map[string]*struct {
			Languages languageEdges `json:"languages"`
		} `json:"data"`
	}
	// gh exits non-zero when GraphQL reports partial errors but still prints
	// the data; only fail when there is nothing usable to decode.
	if jerr := json.Unmarshal([]byte(stdout), &resp); jerr != nil || resp.Data == nil {
		if err != nil {
			return nil, classifyError("GitHub repository languages", stdout, stderr, err)
		}
		if jerr == nil {
			jerr = fmt.Errorf("response has no data")
		}
		return nil, &Error{Kind: KindUnavailable, Msg: fmt.Sprintf("could not decode GitHub languages: %v", jerr), Err: jerr}
	}

	out := make(map[int][]Language, len(batch))
	for n, idx := range batch {
		entry := resp.Data[fmt.Sprintf("r%d", n)]
		if entry == nil {
			continue
		}
		langs := make([]Language, 0, len(entry.Languages.Edges))
		for _, e := range entry.Languages.Edges {
			if e.Node.Name == "" || e.Size <= 0 || entry.Languages.TotalSize <= 0 {
				continue
			}
			langs = append(langs, Language{
				Name:  e.Node.Name,
				Color: e.Node.Color,
				Share: float64(e.Size) / float64(entry.Languages.TotalSize),
			})
		}
		out[idx] = langs
	}
	return out, nil
}
