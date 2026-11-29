package pgwire

import "encoding/binary"

// msgBuf builds one frontend message: a type byte (none for the startup packet), an Int32 length that counts
// itself, then the body.
type msgBuf struct {
	b      []byte
	start0 int
}

// start begins a message of type t; t == 0 begins an untyped one (startup, cancel).
func (m *msgBuf) start(t byte) {
	m.start0 = len(m.b)
	if t != 0 {
		m.b = append(m.b, t)
	}
	m.b = append(m.b, 0, 0, 0, 0)
	if t != 0 {
		m.start0++
	}
}

// finish patches the length of the message started last and returns the whole buffer so far.
func (m *msgBuf) finish() []byte {
	binary.BigEndian.PutUint32(m.b[m.start0:], uint32(len(m.b)-m.start0))
	return m.b
}

func (m *msgBuf) int32(v int32)    { m.b = binary.BigEndian.AppendUint32(m.b, uint32(v)) }
func (m *msgBuf) int16(v int16)    { m.b = binary.BigEndian.AppendUint16(m.b, uint16(v)) }
func (m *msgBuf) bytes(p []byte)   { m.b = append(m.b, p...) }
func (m *msgBuf) cstring(s string) { m.b = append(m.b, s...); m.b = append(m.b, 0) }
