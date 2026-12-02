package pgwire

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// maxMessage bounds one backend message (Postgres itself caps a field at 1 GB).
const maxMessage = 1 << 30

type Config struct {
	Network, Addr string
	User          string
	Password      string
	Database      string
	Params        map[string]string
	DialTimeout   time.Duration
}

type Field struct {
	Name         string
	TableOID     uint32
	ColumnID     int16
	TypeOID      uint32
	TypeSize     int16
	TypeModifier int32
	Format       int16
}

type Result struct {
	Tag      string
	Command  string
	RowCount *int64
	Fields   []Field
	Rows     [][]*string
}

type Conn struct {
	cfg    Config
	nc     net.Conn
	r      *bufio.Reader
	out    []byte
	pid    uint32
	secret uint32
	tx     byte
	broken bool
}

func Dial(ctx context.Context, cfg Config) (*Conn, error) {
	if cfg.User == "" {
		return nil, errors.New("pgwire: no user")
	}
	if cfg.Database == "" {
		cfg.Database = cfg.User
	}
	timeout := cfg.DialTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	d := net.Dialer{Timeout: timeout}
	nc, err := d.DialContext(ctx, cfg.Network, cfg.Addr)
	if err != nil {
		return nil, err
	}
	c := &Conn{cfg: cfg, nc: nc, r: bufio.NewReaderSize(nc, 64<<10), tx: 'I'}
	stop := c.watch(ctx)
	err = c.startup()
	stop()
	if err != nil {
		_ = nc.Close()
		if ce := ctx.Err(); ce != nil {
			return nil, ce
		}
		return nil, err
	}
	return c, nil
}

func (c *Conn) startup() error {
	var m msgBuf
	m.start(0)
	m.int32(196608)
	put := func(k, v string) { m.cstring(k); m.cstring(v) }
	put("user", c.cfg.User)
	put("database", c.cfg.Database)
	put("client_encoding", "UTF8")
	for k, v := range c.cfg.Params {
		switch k {
		case "user", "database", "client_encoding", "replication":
			continue
		}
		put(k, v)
	}
	m.b = append(m.b, 0)
	if err := c.send(m.finish()); err != nil {
		return err
	}
	if err := c.authenticate(); err != nil {
		return err
	}
	for {
		typ, body, err := c.readMsg()
		if err != nil {
			return err
		}
		switch typ {
		case 'K':
			if len(body) >= 8 {
				c.pid = binary.BigEndian.Uint32(body)
				c.secret = binary.BigEndian.Uint32(body[4:])
			}
		case 'Z':
			c.setTx(body)
			return nil
		case 'E':
			return parseError(body)
		}
	}
}

func (c *Conn) watch(ctx context.Context) (stop func()) {
	if dl, ok := ctx.Deadline(); ok {
		_ = c.nc.SetDeadline(dl)
	} else {
		_ = c.nc.SetDeadline(time.Time{})
	}
	if ctx.Done() == nil {
		return func() {}
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case <-ctx.Done():
			_ = c.nc.SetDeadline(time.Unix(1, 0))
		case <-done:
		}
	}()
	return func() {
		close(done)
		<-finished
		_ = c.nc.SetDeadline(time.Time{})
	}
}

func (c *Conn) send(p []byte) error {
	if _, err := c.nc.Write(p); err != nil {
		c.broken = true
		return err
	}
	return nil
}

func (c *Conn) readMsg() (byte, []byte, error) {
	for {
		var hdr [5]byte
		if _, err := io.ReadFull(c.r, hdr[:]); err != nil {
			c.broken = true
			return 0, nil, err
		}
		n := binary.BigEndian.Uint32(hdr[1:])
		if n < 4 || n-4 > maxMessage {
			c.broken = true
			return 0, nil, fmt.Errorf("pgwire: bad message length %d", n)
		}
		body := make([]byte, n-4)
		if _, err := io.ReadFull(c.r, body); err != nil {
			c.broken = true
			return 0, nil, err
		}
		switch hdr[0] {
		case 'N', 'S', 'A':
			continue
		}
		return hdr[0], body, nil
	}
}

func (c *Conn) setTx(body []byte) {
	if len(body) >= 1 {
		c.tx = body[0]
	}
}

func (c *Conn) InTx() bool { return c.tx != 'I' }

func (c *Conn) Broken() bool { return c.broken }

func (c *Conn) Close() error {
	if !c.broken {
		var m msgBuf
		m.start('X')
		_ = c.nc.SetWriteDeadline(time.Now().Add(time.Second))
		_ = c.send(m.finish())
	}
	c.broken = true
	return c.nc.Close()
}

func (c *Conn) Alive() bool {
	if c.broken || c.r.Buffered() > 0 {
		return false
	}
	_ = c.nc.SetReadDeadline(time.Now().Add(100 * time.Microsecond))
	_, err := c.r.Peek(1)
	_ = c.nc.SetReadDeadline(time.Time{})
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func (c *Conn) Simple(ctx context.Context, sql string) error {
	stop := c.watch(ctx)
	defer stop()
	var m msgBuf
	m.start('Q')
	m.cstring(sql)
	if err := c.send(m.finish()); err != nil {
		return c.ioErr(ctx, err)
	}
	var first error
	for {
		typ, body, err := c.readMsg()
		if err != nil {
			return c.ioErr(ctx, err)
		}
		switch typ {
		case 'E':
			if first == nil {
				first = parseError(body)
			}
		case 'Z':
			c.setTx(body)
			return first
		}
	}
}

func (c *Conn) Query(ctx context.Context, sql string, params []*string) (*Result, error) {
	if len(params) > 65535 {
		return nil, errors.New("pgwire: more than 65535 parameters")
	}
	stop := c.watch(ctx)
	defer stop()
	m := msgBuf{b: c.out[:0]}
	m.start('P')
	m.cstring("")
	m.cstring(sql)
	m.int16(0)
	m.finish()
	m.start('B')
	m.cstring("")
	m.cstring("")
	m.int16(0)
	m.int16(int16(len(params)))
	for _, p := range params {
		if p == nil {
			m.int32(-1)
			continue
		}
		m.int32(int32(len(*p)))
		m.b = append(m.b, *p...)
	}
	m.int16(0)
	m.finish()
	m.start('D')
	m.b = append(m.b, 'P')
	m.cstring("")
	m.finish()
	m.start('E')
	m.cstring("")
	m.int32(0)
	m.finish()
	m.start('S')
	buf := m.finish()
	err := c.send(buf)
	c.out = buf[:0]
	if err != nil {
		return nil, c.ioErr(ctx, err)
	}
	res := &Result{}
	var serverErr *Error
	for {
		typ, body, err := c.readMsg()
		if err != nil {
			return nil, c.ioErr(ctx, err)
		}
		switch typ {
		case 'T':
			res.Fields, err = parseRowDescription(body)
			if err != nil {
				c.broken = true
				return nil, err
			}
		case 'D':
			row, err := parseDataRow(body)
			if err != nil {
				c.broken = true
				return nil, err
			}
			res.Rows = append(res.Rows, row)
		case 'C':
			res.Tag = string(body[:indexNul(body)])
			res.Command, res.RowCount = splitTag(res.Tag)
		case 'E':
			serverErr = parseError(body)
		case 'Z':
			c.setTx(body)
			if serverErr != nil {
				return nil, serverErr
			}
			return res, nil
		case '1', '2', 'n', 't', 'I', 's':
		default:
			c.broken = true
			return nil, fmt.Errorf("pgwire: unexpected %q message", typ)
		}
	}
}

// ioErr turns an I/O failure into the context's error when the context caused it. The connection's deadline is the
// context's deadline, so the read can time out a moment before ctx.Err() reports it.
func (c *Conn) ioErr(ctx context.Context, err error) error {
	c.broken = true
	ce := ctx.Err()
	if ce == nil {
		var ne net.Error
		if _, hasDeadline := ctx.Deadline(); hasDeadline && errors.As(err, &ne) && ne.Timeout() {
			ce = context.DeadlineExceeded
		}
	}
	if ce != nil {
		c.cancelRequest()
		return ce
	}
	return err
}

func (c *Conn) cancelRequest() {
	if c.pid == 0 {
		return
	}
	nc, err := net.DialTimeout(c.cfg.Network, c.cfg.Addr, time.Second)
	if err != nil {
		return
	}
	defer nc.Close()
	var m msgBuf
	m.start(0)
	m.int32(80877102)
	m.int32(int32(c.pid))
	m.int32(int32(c.secret))
	_ = nc.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = nc.Write(m.finish())
}

func parseRowDescription(b []byte) ([]Field, error) {
	if len(b) < 2 {
		return nil, errors.New("pgwire: short RowDescription")
	}
	n := int(binary.BigEndian.Uint16(b))
	b = b[2:]
	fields := make([]Field, 0, n)
	for range n {
		end := indexNul(b)
		if end+1+18 > len(b) {
			return nil, errors.New("pgwire: short RowDescription field")
		}
		f := Field{Name: string(b[:end])}
		b = b[end+1:]
		f.TableOID = binary.BigEndian.Uint32(b)
		f.ColumnID = int16(binary.BigEndian.Uint16(b[4:]))
		f.TypeOID = binary.BigEndian.Uint32(b[6:])
		f.TypeSize = int16(binary.BigEndian.Uint16(b[10:]))
		f.TypeModifier = int32(binary.BigEndian.Uint32(b[12:]))
		f.Format = int16(binary.BigEndian.Uint16(b[16:]))
		b = b[18:]
		fields = append(fields, f)
	}
	return fields, nil
}

func parseDataRow(b []byte) ([]*string, error) {
	if len(b) < 2 {
		return nil, errors.New("pgwire: short DataRow")
	}
	n := int(binary.BigEndian.Uint16(b))
	b = b[2:]
	row := make([]*string, n)
	for i := range row {
		if len(b) < 4 {
			return nil, errors.New("pgwire: short DataRow column")
		}
		l := int32(binary.BigEndian.Uint32(b))
		b = b[4:]
		if l < 0 {
			continue
		}
		if int(l) > len(b) {
			return nil, errors.New("pgwire: DataRow column overruns the message")
		}
		s := string(b[:l])
		row[i] = &s
		b = b[l:]
	}
	return row, nil
}

// splitTag returns the command (first word) and row count of a CommandComplete tag. INSERT's tag is
// "INSERT oid rows"; every other counted tag is "WORD rows"; DDL has no count.
func splitTag(tag string) (string, *int64) {
	fields := strings.Fields(tag)
	if len(fields) == 0 {
		return "", nil
	}
	cmd := fields[0]
	idx := 1
	if cmd == "INSERT" {
		idx = 2
	}
	if idx < len(fields) {
		if n, err := strconv.ParseInt(fields[idx], 10, 64); err == nil {
			return cmd, &n
		}
	}
	return cmd, nil
}
