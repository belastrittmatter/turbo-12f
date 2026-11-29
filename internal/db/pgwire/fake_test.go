package pgwire

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"testing"
)

// fakeServer is an in-process Postgres stand-in: it accepts connections on loopback, hands each one to handle and
// records nothing else. Messages are built with the same framing helpers the client uses, but every assertion on
// them is made against literal bytes or decoded fields in the tests.
type fakeServer struct {
	l net.Listener
}

func newFakeServer(t *testing.T, handle func(*fakeConn)) *fakeServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer nc.Close()
				handle(&fakeConn{t: t, nc: nc, r: bufio.NewReader(nc)})
			}()
		}
	}()
	return &fakeServer{l: l}
}

func (s *fakeServer) cfg() Config {
	return Config{Network: "tcp", Addr: s.l.Addr().String(), User: "alice", Password: "pw", Database: "db1"}
}

type fakeConn struct {
	t  *testing.T
	nc net.Conn
	r  *bufio.Reader
}

// startup reads the startup packet (or a cancel request) and returns its protocol code and the key/value pairs.
func (f *fakeConn) startup() (uint32, map[string]string, []byte) {
	f.t.Helper()
	var n [4]byte
	if _, err := io.ReadFull(f.r, n[:]); err != nil {
		f.t.Errorf("fake: read startup length: %v", err)
		return 0, nil, nil
	}
	body := make([]byte, binary.BigEndian.Uint32(n[:])-4)
	if _, err := io.ReadFull(f.r, body); err != nil {
		f.t.Errorf("fake: read startup: %v", err)
		return 0, nil, nil
	}
	code := binary.BigEndian.Uint32(body)
	kv := map[string]string{}
	rest := body[4:]
	if code == 196608 {
		for len(rest) > 1 {
			k := rest[:indexNul(rest)]
			rest = rest[len(k)+1:]
			v := rest[:indexNul(rest)]
			rest = rest[len(v)+1:]
			kv[string(k)] = string(v)
		}
	}
	return code, kv, body[4:]
}

// read reads one frontend message.
func (f *fakeConn) read() (byte, []byte) {
	f.t.Helper()
	var hdr [5]byte
	if _, err := io.ReadFull(f.r, hdr[:]); err != nil {
		return 0, nil
	}
	body := make([]byte, binary.BigEndian.Uint32(hdr[1:])-4)
	if _, err := io.ReadFull(f.r, body); err != nil {
		return 0, nil
	}
	return hdr[0], body
}

func (f *fakeConn) write(typ byte, body ...[]byte) {
	f.t.Helper()
	var m msgBuf
	m.start(typ)
	for _, b := range body {
		m.bytes(b)
	}
	_, _ = f.nc.Write(m.finish()) // the client may have hung up already
}

func be32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
func be16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func cs(s string) []byte   { return append([]byte(s), 0) }

func (f *fakeConn) authOK() { f.write('R', be32(0)) }

// ready finishes startup: parameter status, backend key, ReadyForQuery.
func (f *fakeConn) ready() {
	f.write('S', cs("server_version"), cs("18.0"))
	f.write('K', be32(4242), be32(777))
	f.write('Z', []byte{'I'})
}

func (f *fakeConn) readyFor(status byte) { f.write('Z', []byte{status}) }

// extended reads Parse, Bind, Describe, Execute, Sync and returns the SQL and the bound parameters.
func (f *fakeConn) extended() (sql string, params []*string) {
	f.t.Helper()
	var got string
	for {
		typ, body := f.read()
		got += string(typ)
		switch typ {
		case 'P':
			name := body[:indexNul(body)]
			rest := body[len(name)+1:]
			q := rest[:indexNul(rest)]
			sql = string(q)
			if n := binary.BigEndian.Uint16(rest[len(q)+1:]); n != 0 {
				f.t.Errorf("fake: Parse declared %d parameter types, want 0", n)
			}
		case 'B':
			rest := body
			for range 2 { // portal, statement
				rest = rest[indexNul(rest)+1:]
			}
			if n := binary.BigEndian.Uint16(rest); n != 0 {
				f.t.Errorf("fake: Bind has %d parameter format codes, want 0 (all text)", n)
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
				s := string(rest[:l])
				params = append(params, &s)
				rest = rest[l:]
			}
			if n := binary.BigEndian.Uint16(rest); n != 0 {
				f.t.Errorf("fake: Bind has %d result format codes, want 0 (all text)", n)
			}
		case 'S':
			if got != "PBDES" {
				f.t.Errorf("fake: message sequence %q, want PBDES", got)
			}
			return sql, params
		case 0:
			return "", nil
		}
	}
}

func rowDesc(cols ...[2]any) []byte {
	b := be16(uint16(len(cols)))
	for _, c := range cols {
		b = append(b, cs(c[0].(string))...)
		b = append(b, be32(0)...) // table oid
		b = append(b, be16(0)...) // column id
		b = append(b, be32(c[1].(uint32))...)
		b = append(b, be16(0xffff)...) // size -1
		b = append(b, be32(0xffffffff)...)
		b = append(b, be16(0)...)
	}
	return b
}

func dataRow(vals ...*string) []byte {
	b := be16(uint16(len(vals)))
	for _, v := range vals {
		if v == nil {
			b = append(b, be32(0xffffffff)...)
			continue
		}
		b = append(b, be32(uint32(len(*v)))...)
		b = append(b, *v...)
	}
	return b
}

func sp(s string) *string { return &s }

func errFields(kv ...any) []byte {
	var b []byte
	for i := 0; i < len(kv); i += 2 {
		b = append(b, byte(kv[i].(rune)))
		b = append(b, cs(kv[i+1].(string))...)
	}
	return append(b, 0)
}
