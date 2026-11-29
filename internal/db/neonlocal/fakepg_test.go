package neonlocal

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
)

// reply is what the fake Postgres answers to one extended-protocol statement.
type reply struct {
	fields [][2]any // name, type oid
	rows   [][]*string
	tag    string
	err    []byte // an ErrorResponse body, built with errBody
}

// fakePG is a scriptable Postgres stand-in speaking just enough of the protocol for the shim: trust auth, the simple
// protocol for BEGIN/COMMIT/ROLLBACK/DISCARD, and the extended protocol answered by script.
type fakePG struct {
	l       net.Listener
	script  func(sql string, params []*string) reply
	mu      sync.Mutex
	log     []string // every statement the shim sent, in order, across all connections ("simple: BEGIN", "sql: select 1")
	dials   int
	startup []map[string]string
}

func newFakePG(t *testing.T, script func(sql string, params []*string) reply) *fakePG {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	f := &fakePG{l: l, script: script}
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.dials++
			f.mu.Unlock()
			go f.serve(nc)
		}
	}()
	return f
}

func (f *fakePG) addr() string { return f.l.Addr().String() }

func (f *fakePG) statements() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.log...)
}

func (f *fakePG) record(s string) {
	f.mu.Lock()
	f.log = append(f.log, s)
	f.mu.Unlock()
}

func frame(typ byte, parts ...[]byte) []byte {
	n := 4
	for _, p := range parts {
		n += len(p)
	}
	b := []byte{typ}
	b = binary.BigEndian.AppendUint32(b, uint32(n))
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func u32(v uint32) []byte  { return binary.BigEndian.AppendUint32(nil, v) }
func u16(v uint16) []byte  { return binary.BigEndian.AppendUint16(nil, v) }
func cstr(s string) []byte { return append([]byte(s), 0) }

func errBody(kv ...string) []byte {
	var b []byte
	for i := 0; i < len(kv); i += 2 {
		b = append(b, kv[i][0])
		b = append(b, cstr(kv[i+1])...)
	}
	return append(b, 0)
}

func sp(s string) *string { return &s }

func (f *fakePG) serve(nc net.Conn) {
	defer nc.Close()
	r := bufio.NewReader(nc)
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return
	}
	body := make([]byte, binary.BigEndian.Uint32(n[:])-4)
	if _, err := io.ReadFull(r, body); err != nil {
		return
	}
	kv := map[string]string{}
	rest := body[4:]
	for len(rest) > 1 {
		k := rest[:strings.IndexByte(string(rest), 0)]
		rest = rest[len(k)+1:]
		v := rest[:strings.IndexByte(string(rest), 0)]
		rest = rest[len(v)+1:]
		kv[string(k)] = string(v)
	}
	f.mu.Lock()
	f.startup = append(f.startup, kv)
	f.mu.Unlock()
	nc.Write(frame('R', u32(0)))
	nc.Write(frame('K', u32(1), u32(2)))
	nc.Write(frame('Z', []byte{'I'}))
	tx := byte('I')
	var sql string
	var params []*string
	for {
		var hdr [5]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return
		}
		msg := make([]byte, binary.BigEndian.Uint32(hdr[1:])-4)
		if _, err := io.ReadFull(r, msg); err != nil {
			return
		}
		switch hdr[0] {
		case 'X':
			return
		case 'Q':
			q := strings.TrimSuffix(string(msg), "\x00")
			f.record("simple: " + q)
			switch {
			case strings.HasPrefix(q, "BEGIN"):
				tx = 'T'
			case q == "COMMIT" || q == "ROLLBACK":
				tx = 'I'
			}
			tag := strings.Fields(q)[0]
			nc.Write(frame('C', cstr(tag)))
			nc.Write(frame('Z', []byte{tx}))
		case 'P':
			name := msg[:strings.IndexByte(string(msg), 0)]
			rest := msg[len(name)+1:]
			q := rest[:strings.IndexByte(string(rest), 0)]
			sql, params = string(q), nil
		case 'B':
			rest := msg
			for range 2 {
				rest = rest[strings.IndexByte(string(rest), 0)+1:]
			}
			rest = rest[2:]
			np := int(binary.BigEndian.Uint16(rest))
			rest = rest[2:]
			for range np {
				l := int32(binary.BigEndian.Uint32(rest))
				rest = rest[4:]
				if l < 0 {
					params = append(params, nil)
					continue
				}
				params = append(params, sp(string(rest[:l])))
				rest = rest[l:]
			}
		case 'S':
			f.record("sql: " + sql)
			rep := f.script(sql, params)
			if rep.err != nil {
				nc.Write(frame('E', rep.err))
				if tx == 'T' {
					tx = 'E'
				}
				nc.Write(frame('Z', []byte{tx}))
				continue
			}
			nc.Write(frame('1'))
			nc.Write(frame('2'))
			if rep.fields != nil {
				d := u16(uint16(len(rep.fields)))
				for _, fl := range rep.fields {
					d = append(d, cstr(fl[0].(string))...)
					d = append(d, u32(16384)...)
					d = append(d, u16(2)...)
					d = append(d, u32(fl[1].(uint32))...)
					d = append(d, u16(4)...)
					d = append(d, u32(0xffffffff)...)
					d = append(d, u16(0)...)
				}
				nc.Write(frame('T', d))
			} else {
				nc.Write(frame('n'))
			}
			for _, row := range rep.rows {
				d := u16(uint16(len(row)))
				for _, v := range row {
					if v == nil {
						d = append(d, u32(0xffffffff)...)
						continue
					}
					d = append(d, u32(uint32(len(*v)))...)
					d = append(d, *v...)
				}
				nc.Write(frame('D', d))
			}
			nc.Write(frame('C', cstr(rep.tag)))
			nc.Write(frame('Z', []byte{tx}))
		}
	}
}

func (f *fakePG) dialCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dials
}
