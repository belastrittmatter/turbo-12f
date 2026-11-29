package neonlocal

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db/pgwire"
)

// Type OIDs whose text Neon turns into a JSON value when Neon-Raw-Text-Output is off. Every other type, int8
// included (it may not fit a JS number), stays a string.
const (
	oidBool   = 16
	oidInt2   = 21
	oidInt4   = 23
	oidOID    = 26
	oidFloat4 = 700
	oidFloat8 = 701
	oidJSON   = 114
	oidJSONB  = 3802
)

// arrayElem maps the OID of an array type to its element type.
var arrayElem = map[uint32]uint32{
	1000: oidBool,   // _bool
	1005: oidInt2,   // _int2
	1007: oidInt4,   // _int4
	1028: oidOID,    // _oid
	1021: oidFloat4, // _float4
	1022: oidFloat8, // _float8
	199:  oidJSON,   // _json
	3807: oidJSONB,  // _jsonb
	1009: 25,        // _text
	1015: 1043,      // _varchar
	1016: 20,        // _int8
	1014: 1042,      // _bpchar
	1182: 1082,      // _date
	1115: 1114,      // _timestamp
	1185: 1184,      // _timestamptz
	1231: 1700,      // _numeric
	2951: 2950,      // _uuid
	1001: 17,        // _bytea
	1270: 1083,      // _timetz
	1183: 1083,      // _time
	1187: 1186,      // _interval
	1041: 869,       // _inet
	651:  650,       // _cidr
}

// encodeResult renders one statement's result as Neon does: command, fields, rowCount, rows, rowAsArray.
func encodeResult(res *pgwire.Result, rawText, arrayMode bool) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"command":`)
	writeString(&b, res.Command)
	b.WriteString(`,"fields":[`)
	for i, f := range res.Fields {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"name":`)
		writeString(&b, f.Name)
		b.WriteString(`,"dataTypeID":` + strconv.FormatUint(uint64(f.TypeOID), 10))
		b.WriteString(`,"tableID":` + strconv.FormatUint(uint64(f.TableOID), 10))
		b.WriteString(`,"columnID":` + strconv.Itoa(int(f.ColumnID)))
		b.WriteString(`,"dataTypeSize":` + strconv.Itoa(int(f.TypeSize)))
		b.WriteString(`,"dataTypeModifier":` + strconv.Itoa(int(f.TypeModifier)))
		b.WriteString(`,"format":"text"}`)
	}
	b.WriteString(`],"rowCount":`)
	if res.RowCount == nil {
		b.WriteString("null")
	} else {
		b.WriteString(strconv.FormatInt(*res.RowCount, 10))
	}
	b.WriteString(`,"rows":[`)
	for i, row := range res.Rows {
		if i > 0 {
			b.WriteByte(',')
		}
		if arrayMode {
			b.WriteByte('[')
		} else {
			b.WriteByte('{')
		}
		for j, v := range row {
			if j > 0 {
				b.WriteByte(',')
			}
			if !arrayMode {
				writeString(&b, res.Fields[j].Name)
				b.WriteByte(':')
			}
			if err := writeValue(&b, v, res.Fields[j].TypeOID, rawText); err != nil {
				return nil, err
			}
		}
		if arrayMode {
			b.WriteByte(']')
		} else {
			b.WriteByte('}')
		}
	}
	b.WriteString(`],"rowAsArray":`)
	b.WriteString(strconv.FormatBool(arrayMode))
	b.WriteByte('}')
	return b.Bytes(), nil
}

func writeString(b *bytes.Buffer, s string) {
	enc, _ := json.Marshal(s)
	b.Write(enc)
}

func writeValue(b *bytes.Buffer, v *string, oid uint32, rawText bool) error {
	if v == nil {
		b.WriteString("null")
		return nil
	}
	if rawText {
		writeString(b, *v)
		return nil
	}
	return writeTyped(b, *v, oid)
}

// writeTyped is Neon's text-to-JSON mapping for one non-null value.
func writeTyped(b *bytes.Buffer, s string, oid uint32) error {
	if elem, ok := arrayElem[oid]; ok {
		if v, ok := parseArray(s); ok {
			return writeArrayValue(b, v, elem)
		}
		writeString(b, s)
		return nil
	}
	switch oid {
	case oidBool:
		switch s {
		case "t":
			b.WriteString("true")
		case "f":
			b.WriteString("false")
		default:
			writeString(b, s)
		}
	case oidInt2, oidInt4, oidOID:
		if _, err := strconv.ParseInt(s, 10, 64); err != nil {
			writeString(b, s)
		} else {
			b.WriteString(s)
		}
	case oidFloat4, oidFloat8:
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			writeString(b, s) // NaN and Infinity are not JSON numbers
		} else {
			b.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
		}
	case oidJSON, oidJSONB:
		if json.Valid([]byte(s)) {
			b.WriteString(s)
		} else {
			writeString(b, s)
		}
	default:
		writeString(b, s)
	}
	return nil
}

// arrayVal is a parsed Postgres array: nested arrays, strings, or nil for NULL.
type arrayVal struct {
	elems []arrayVal
	text  *string
	leaf  bool
}

func writeArrayValue(b *bytes.Buffer, v arrayVal, elem uint32) error {
	if v.leaf {
		if v.text == nil {
			b.WriteString("null")
			return nil
		}
		return writeTyped(b, *v.text, elem)
	}
	b.WriteByte('[')
	for i, e := range v.elems {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := writeArrayValue(b, e, elem); err != nil {
			return err
		}
	}
	b.WriteByte(']')
	return nil
}

// parseArray reads Postgres's array text ({a,"b c",NULL,{x,y}}). It refuses (false) the optional dimension prefix
// ([0:1]={…}) and anything malformed.
func parseArray(s string) (arrayVal, bool) {
	p := &arrayParser{s: s}
	v, ok := p.array()
	if !ok || p.i != len(s) {
		return arrayVal{}, false
	}
	return v, true
}

type arrayParser struct {
	s string
	i int
}

func (p *arrayParser) array() (arrayVal, bool) {
	if p.i >= len(p.s) || p.s[p.i] != '{' {
		return arrayVal{}, false
	}
	p.i++
	v := arrayVal{elems: []arrayVal{}}
	if p.i < len(p.s) && p.s[p.i] == '}' {
		p.i++
		return v, true
	}
	for {
		if p.i >= len(p.s) {
			return v, false
		}
		var e arrayVal
		var ok bool
		switch p.s[p.i] {
		case '{':
			e, ok = p.array()
		case '"':
			e, ok = p.quoted()
		default:
			e, ok = p.bare()
		}
		if !ok {
			return v, false
		}
		v.elems = append(v.elems, e)
		if p.i >= len(p.s) {
			return v, false
		}
		c := p.s[p.i]
		p.i++
		if c == '}' {
			return v, true
		}
		if c != ',' {
			return v, false
		}
	}
}

func (p *arrayParser) quoted() (arrayVal, bool) {
	p.i++ // opening quote
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch c {
		case '\\':
			p.i++
			if p.i >= len(p.s) {
				return arrayVal{}, false
			}
			b.WriteByte(p.s[p.i])
		case '"':
			p.i++
			s := b.String()
			return arrayVal{leaf: true, text: &s}, true
		default:
			b.WriteByte(c)
		}
		p.i++
	}
	return arrayVal{}, false
}

func (p *arrayParser) bare() (arrayVal, bool) {
	start := p.i
	for p.i < len(p.s) && p.s[p.i] != ',' && p.s[p.i] != '}' {
		p.i++
	}
	s := p.s[start:p.i]
	if s == "" {
		return arrayVal{}, false
	}
	if s == "NULL" {
		return arrayVal{leaf: true}, true
	}
	return arrayVal{leaf: true, text: &s}, true
}

// encodeError renders a server error as Neon's error body.
func encodeError(e *pgwire.Error) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	field := func(name, v string, first bool) {
		if !first {
			b.WriteByte(',')
		}
		b.WriteString(`"` + name + `":`)
		if v == "" {
			b.WriteString("null")
		} else {
			writeString(&b, v)
		}
	}
	field("message", e.Message, true)
	field("code", e.Code, false)
	field("detail", e.Detail, false)
	field("hint", e.Hint, false)
	field("position", e.Position, false)
	field("internalPosition", e.InternalPosition, false)
	field("internalQuery", e.InternalQuery, false)
	field("severity", e.Severity, false)
	field("where", e.Where, false)
	field("schema", e.Schema, false)
	field("table", e.Table, false)
	field("column", e.Column, false)
	field("dataType", e.DataType, false)
	field("constraint", e.Constraint, false)
	field("file", e.File, false)
	b.WriteString(`,"line":`)
	if _, err := strconv.Atoi(e.Line); err == nil {
		b.WriteString(e.Line)
	} else {
		b.WriteString("null")
	}
	field("routine", e.Routine, false)
	b.WriteByte('}')
	return b.Bytes()
}

// encodeMessage renders an error that did not come from Postgres: {"message":…}.
func encodeMessage(msg string, retryable bool) []byte {
	var b bytes.Buffer
	b.WriteString(`{"message":`)
	writeString(&b, msg)
	if retryable {
		b.WriteString(`,"neon:retryable":true`)
	}
	b.WriteByte('}')
	return b.Bytes()
}
