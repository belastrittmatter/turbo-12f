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

// Config says where and as whom to connect.
type Config struct {
	// Network and Addr are what net.Dial takes: "unix" and a socket path, or "tcp" and host:port.
	Network, Addr string
	User          string
	Password      string
	Database      string // default: the user name
	// Params are extra startup parameters (TimeZone, options, application_name…). client_encoding is always UTF8.
	Params      map[string]string
	DialTimeout time.Duration // default 10s
}

// Field describes one result column, as the server's RowDescription does.
type Field struct {
	Name         string
	TableOID     uint32
	ColumnID     int16
	TypeOID      uint32
	TypeSize     int16
	TypeModifier int32
	Format       int16 // 0 text, always, in this client
}

// Result is what one statement returned. Every value is the server's text; nil is SQL NULL.
type Result struct {
	// Tag is the CommandComplete tag ("INSERT 0 1", "SELECT 3", "CREATE TABLE"), empty for an empty query.
	Tag string
	// Command is the tag's first word.
	Command string
	// RowCount is the number of rows the tag reports; nil when the tag has none (DDL).
	RowCount *int64
	Fields   []Field
	Rows     [][]*string
}

// Conn is one connection. It is not safe for concurrent use.
type Conn struct {
	cfg    Config
	nc     net.Conn
	r      *bufio.Reader
	out    []byte
	pid    uint32
	secret uint32
	tx     byte // last ReadyForQuery status: 'I' idle, 'T' in a transaction, 'E' failed transaction
	broken bool
}

// Dial connects, authenticates and waits until the server is ready for a query.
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
	m.int32(196608) // protocol 3.0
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

// watch makes ctx cancel or time out any blocked read or write on the connection. The returned function ends the
// watch. A connection whose I/O was interrupted is broken and must be closed.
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

// readMsg reads one backend message and returns its type and body. Notices, parameter status and notifications are
// consumed here and never returned.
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

// InTx reports whether the server last said it is inside a transaction block (open or failed).
func (c *Conn) InTx() bool { return c.tx != 'I' }

// Broken reports that the connection hit an I/O or protocol error and must not be reused.
func (c *Conn) Broken() bool { return c.broken }

// Close says goodbye and closes the connection.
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

// Alive reports whether an idle connection is still open: the server has not closed it and sent nothing unasked.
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

// Simple runs statements through the simple query protocol (no parameters, any number of statements, results
// discarded). It is for BEGIN, COMMIT, SET and DISCARD.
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

// Query runs one statement with the extended protocol: Parse (server infers parameter types), Bind (text
// parameters, text results), Describe, Execute, Sync. A nil parameter is NULL. A server error is returned as
// *Error and leaves the connection usable (inside a transaction it is then in the failed state).
func (c *Conn) Query(ctx context.Context, sql string, params []*string) (*Result, error) {
	if len(params) > 65535 {
		return nil, errors.New("pgwire: more than 65535 parameters")
	}
	stop := c.watch(ctx)
	defer stop()
	m := msgBuf{b: c.out[:0]}
	m.start('P')
	m.cstring("") // unnamed statement
	m.cstring(sql)
	m.int16(0) // let the server infer every parameter type
	m.finish()
	m.start('B')
	m.cstring("") // unnamed portal
	m.cstring("") // unnamed statement
	m.int16(0)    // all parameters text
	m.int16(int16(len(params)))
	for _, p := range params {
		if p == nil {
			m.int32(-1)
			continue
		}
		m.int32(int32(len(*p)))
		m.b = append(m.b, *p...)
	}
	m.int16(0) // all results text
	m.finish()
	m.start('D')
	m.b = append(m.b, 'P')
	m.cstring("")
	m.finish()
	m.start('E')
	m.cstring("")
	m.int32(0) // no row limit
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
			// ParseComplete, BindComplete, NoData, ParameterDescription, EmptyQueryResponse, PortalSuspended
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

// cancelRequest asks the server, on a fresh connection, to stop what this connection is running.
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
