package neonlocal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// query is one statement of a request: SQL and its parameters already rendered as the text Postgres takes.
type query struct {
	sql    string
	params []*string
}

type rawQuery struct {
	Query  *string           `json:"query"`
	Params []json.RawMessage `json:"params"`
}

// request is a decoded POST /sql body.
type request struct {
	batch   bool
	queries []query
}

// decodeRequest parses {"query","params"} or {"queries":[{"query","params"},…]}.
func decodeRequest(body []byte) (*request, error) {
	var top struct {
		rawQuery
		Queries *[]rawQuery `json:"queries"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&top); err != nil {
		return nil, fmt.Errorf("invalid request body: %v", err)
	}
	var raws []rawQuery
	req := &request{}
	switch {
	case top.Queries != nil && top.Query != nil:
		return nil, errors.New(`invalid request body: give either "query" or "queries", not both`)
	case top.Queries != nil:
		req.batch = true
		raws = *top.Queries
	case top.Query != nil:
		raws = []rawQuery{top.rawQuery}
	default:
		return nil, errors.New(`invalid request body: missing "query"`)
	}
	for i, rq := range raws {
		if rq.Query == nil {
			return nil, fmt.Errorf(`invalid request body: queries[%d] has no "query"`, i)
		}
		q := query{sql: *rq.Query, params: make([]*string, len(rq.Params))}
		for j, p := range rq.Params {
			s, err := paramText(p)
			if err != nil {
				return nil, fmt.Errorf("invalid request body: parameter $%d: %v", j+1, err)
			}
			q.params[j] = s
		}
		req.queries = append(req.queries, q)
	}
	return req, nil
}

// paramText renders a JSON parameter the way Neon's proxy does: null is NULL, a string is itself, a number or
// boolean is its JSON text, an array is a Postgres array literal, an object is compact JSON text.
func paramText(raw json.RawMessage) (*string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, errors.New("empty value")
	}
	switch raw[0] {
	case 'n':
		return nil, nil
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		if strings.IndexByte(s, 0) >= 0 {
			return nil, errors.New("a string with a NUL byte cannot be sent to Postgres")
		}
		return &s, nil
	case '[':
		var elems []json.RawMessage
		if err := json.Unmarshal(raw, &elems); err != nil {
			return nil, err
		}
		var b strings.Builder
		if err := writeArray(&b, elems); err != nil {
			return nil, err
		}
		s := b.String()
		return &s, nil
	case '{':
		var buf bytes.Buffer
		if err := json.Compact(&buf, raw); err != nil {
			return nil, err
		}
		s := buf.String()
		return &s, nil
	default: // true, false, number
		s := string(raw)
		return &s, nil
	}
}

func writeArray(b *strings.Builder, elems []json.RawMessage) error {
	b.WriteByte('{')
	for i, e := range elems {
		if i > 0 {
			b.WriteByte(',')
		}
		e = bytes.TrimSpace(e)
		if len(e) == 0 {
			return errors.New("empty array element")
		}
		switch e[0] {
		case 'n':
			b.WriteString("NULL")
		case '[':
			var inner []json.RawMessage
			if err := json.Unmarshal(e, &inner); err != nil {
				return err
			}
			if err := writeArray(b, inner); err != nil {
				return err
			}
		case '"', '{':
			p, err := paramText(e)
			if err != nil {
				return err
			}
			quoteArrayElem(b, *p)
		default:
			b.Write(e)
		}
	}
	b.WriteByte('}')
	return nil
}

func quoteArrayElem(b *strings.Builder, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		if s[i] == '"' || s[i] == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('"')
}

// batchOptions are the Neon-Batch-* headers.
type batchOptions struct {
	isolation  string // "" or the SQL spelling ("READ COMMITTED")
	readOnly   bool
	deferrable bool
}

var isolationLevels = map[string]string{
	"ReadUncommitted": "READ UNCOMMITTED",
	"ReadCommitted":   "READ COMMITTED",
	"RepeatableRead":  "REPEATABLE READ",
	"Serializable":    "SERIALIZABLE",
}

func parseBatchOptions(isolation, readOnly, deferrable string) (batchOptions, error) {
	var o batchOptions
	if isolation != "" {
		lvl, ok := isolationLevels[isolation]
		if !ok {
			return o, fmt.Errorf("invalid Neon-Batch-Isolation-Level %q: want ReadUncommitted, ReadCommitted, RepeatableRead or Serializable", isolation)
		}
		o.isolation = lvl
	}
	var err error
	if o.readOnly, err = parseBool("Neon-Batch-Read-Only", readOnly); err != nil {
		return o, err
	}
	o.deferrable, err = parseBool("Neon-Batch-Deferrable", deferrable)
	return o, err
}

func parseBool(header, v string) (bool, error) {
	switch v {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}
	return false, fmt.Errorf("invalid %s %q: want true or false", header, v)
}

// begin is the BEGIN statement of a batch.
func (o batchOptions) begin() string {
	s := "BEGIN"
	if o.isolation != "" {
		s += " ISOLATION LEVEL " + o.isolation
	}
	if o.readOnly {
		s += " READ ONLY"
	}
	if o.deferrable {
		s += " DEFERRABLE"
	}
	return s
}
