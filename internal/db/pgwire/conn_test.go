package pgwire

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func ctxT(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestStartupPacketAndTrustAuth(t *testing.T) {
	got := make(chan map[string]string, 1)
	srv := newFakeServer(t, func(f *fakeConn) {
		code, kv, _ := f.startup()
		if code != 196608 {
			t.Errorf("protocol = %d, want 196608 (3.0)", code)
		}
		got <- kv
		f.authOK()
		f.write('N', errFields('S', "NOTICE", 'M', "hello")) // ignored
		f.ready()
		f.read()
	})
	cfg := srv.cfg()
	cfg.Params = map[string]string{"TimeZone": "GMT", "client_encoding": "SQL_ASCII", "options": "-c search_path=x"}
	c, err := Dial(ctxT(t), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	want := map[string]string{"user": "alice", "database": "db1", "client_encoding": "UTF8", "TimeZone": "GMT", "options": "-c search_path=x"}
	if kv := <-got; !reflect.DeepEqual(kv, want) {
		t.Fatalf("startup params = %v, want %v", kv, want)
	}
	if c.pid != 4242 || c.secret != 777 || c.InTx() {
		t.Fatalf("pid %d secret %d tx %q", c.pid, c.secret, c.tx)
	}
}

func TestQueryExtendedProtocolRoundTrip(t *testing.T) {
	srv := newFakeServer(t, func(f *fakeConn) {
		f.startup()
		f.authOK()
		f.ready()
		for {
			sql, params := f.extended()
			if sql == "" {
				return
			}
			if sql != "SELECT $1::text, $2::int, $3::text" || len(params) != 3 || *params[0] != "héllo" || params[1] != nil || *params[2] != "" {
				t.Errorf("fake got sql %q params %v", sql, params)
			}
			f.write('1')
			f.write('2')
			f.write('T', rowDesc([2]any{"a", uint32(25)}, [2]any{"b", uint32(23)}, [2]any{"c", uint32(17)}))
			f.write('D', dataRow(sp("héllo"), nil, sp(`\x00ff`)))
			f.write('D', dataRow(sp(""), sp("7"), nil))
			f.write('N', errFields('S', "NOTICE", 'M', "ignored"))
			f.write('C', cs("SELECT 2"))
			f.readyFor('I')
		}
	})
	c, err := Dial(ctxT(t), srv.cfg())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	res, err := c.Query(ctxT(t), "SELECT $1::text, $2::int, $3::text", []*string{sp("héllo"), nil, sp("")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Tag != "SELECT 2" || res.Command != "SELECT" || res.RowCount == nil || *res.RowCount != 2 {
		t.Fatalf("tag %q command %q count %v", res.Tag, res.Command, res.RowCount)
	}
	if len(res.Fields) != 3 || res.Fields[0].Name != "a" || res.Fields[0].TypeOID != 25 || res.Fields[2].TypeOID != 17 || res.Fields[1].TypeModifier != -1 || res.Fields[1].TypeSize != -1 {
		t.Fatalf("fields = %+v", res.Fields)
	}
	if len(res.Rows) != 2 || *res.Rows[0][0] != "héllo" || res.Rows[0][1] != nil || *res.Rows[0][2] != `\x00ff` || *res.Rows[1][0] != "" || *res.Rows[1][1] != "7" || res.Rows[1][2] != nil {
		t.Fatalf("rows = %v", res.Rows)
	}
	// the connection is reusable
	if _, err := c.Query(ctxT(t), "SELECT $1::text, $2::int, $3::text", []*string{sp("héllo"), nil, sp("")}); err != nil {
		t.Fatalf("second query: %v", err)
	}
}

func TestServerErrorCarriesEveryFieldAndLeavesConnUsable(t *testing.T) {
	srv := newFakeServer(t, func(f *fakeConn) {
		f.startup()
		f.authOK()
		f.ready()
		f.extended()
		f.write('E', errFields('S', "FEHLER", 'V', "ERROR", 'C', "23505", 'M', "duplicate key", 'D', "Key (id)=(1) exists.", 'H', "h",
			'P', "9", 'p', "3", 'q', "iq", 'W', "w", 's', "sch", 't', "u", 'c', "id", 'd', "dt", 'n', "u_pkey", 'F', "nbtinsert.c", 'L', "666", 'R', "_bt_check_unique"))
		f.readyFor('E') // inside a failed transaction block
		f.extended()
		f.write('C', cs("ROLLBACK"))
		f.readyFor('I')
		f.read()
	})
	c, err := Dial(ctxT(t), srv.cfg())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Query(ctxT(t), "INSERT", nil)
	var pe *Error
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want *Error", err)
	}
	want := Error{Severity: "ERROR", Code: "23505", Message: "duplicate key", Detail: "Key (id)=(1) exists.", Hint: "h", Position: "9", InternalPosition: "3",
		InternalQuery: "iq", Where: "w", Schema: "sch", Table: "u", Column: "id", DataType: "dt", Constraint: "u_pkey", File: "nbtinsert.c", Line: "666", Routine: "_bt_check_unique"}
	if *pe != want {
		t.Fatalf("error = %+v\nwant    %+v", *pe, want)
	}
	if !c.InTx() || c.Broken() {
		t.Fatalf("after a server error inside a transaction: InTx %v Broken %v", c.InTx(), c.Broken())
	}
	res, err := c.Query(ctxT(t), "ROLLBACK", nil)
	if err != nil || res.Command != "ROLLBACK" || res.RowCount != nil || c.InTx() {
		t.Fatalf("ROLLBACK: %+v %v InTx %v", res, err, c.InTx())
	}
}

func TestSimpleQueryReportsFirstErrorAndWaitsForReady(t *testing.T) {
	srv := newFakeServer(t, func(f *fakeConn) {
		f.startup()
		f.authOK()
		f.ready()
		typ, body := f.read()
		if typ != 'Q' || string(body) != "BEGIN\x00" {
			t.Errorf("simple query = %q %q", typ, body)
		}
		f.write('C', cs("BEGIN"))
		f.readyFor('T')
		f.read()
		f.write('E', errFields('S', "ERROR", 'C', "42601", 'M', "syntax"))
		f.write('E', errFields('S', "ERROR", 'C', "99999", 'M', "second"))
		f.readyFor('I')
		f.read()
	})
	c, err := Dial(ctxT(t), srv.cfg())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Simple(ctxT(t), "BEGIN"); err != nil || !c.InTx() {
		t.Fatalf("BEGIN: %v InTx %v", err, c.InTx())
	}
	var pe *Error
	if err := c.Simple(ctxT(t), "BOGUS"); !errors.As(err, &pe) || pe.Code != "42601" || c.InTx() {
		t.Fatalf("BOGUS: %v", err)
	}
}

func TestStartupErrorIsReturnedAsError(t *testing.T) {
	srv := newFakeServer(t, func(f *fakeConn) {
		f.startup()
		f.write('E', errFields('S', "FATAL", 'C', "3D000", 'M', `database "nope" does not exist`))
	})
	_, err := Dial(ctxT(t), srv.cfg())
	var pe *Error
	if !errors.As(err, &pe) || pe.Code != "3D000" || pe.Severity != "FATAL" {
		t.Fatalf("err = %v", err)
	}
}

func TestBadFramingBreaksTheConnection(t *testing.T) {
	for name, send := range map[string]func(*fakeConn){
		"length below 4": func(f *fakeConn) { f.nc.Write([]byte{'Z', 0, 0, 0, 3}) },
		"truncated body": func(f *fakeConn) { f.nc.Write([]byte{'T', 0, 0, 0, 20, 1}); f.nc.Close() },
		"short DataRow":  func(f *fakeConn) { f.write('D', be16(2), be32(1)) },
		"unknown type":   func(f *fakeConn) { f.write('?') },
	} {
		t.Run(name, func(t *testing.T) {
			srv := newFakeServer(t, func(f *fakeConn) {
				f.startup()
				f.authOK()
				f.ready()
				f.extended()
				send(f)
				f.read()
			})
			c, err := Dial(ctxT(t), srv.cfg())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if _, err := c.Query(ctxT(t), "SELECT 1", nil); err == nil || !c.Broken() {
				t.Fatalf("err %v broken %v, want an error and a broken connection", err, c.Broken())
			}
		})
	}
}

func TestContextTimeoutBreaksConnAndSendsCancelRequest(t *testing.T) {
	cancelled := make(chan [2]uint32, 1)
	srv := newFakeServer(t, func(f *fakeConn) {
		code, _, rest := f.startup()
		if code == 80877102 {
			cancelled <- [2]uint32{uint32(rest[0])<<24 | uint32(rest[1])<<16 | uint32(rest[2])<<8 | uint32(rest[3]), uint32(rest[4])<<24 | uint32(rest[5])<<16 | uint32(rest[6])<<8 | uint32(rest[7])}
			return
		}
		f.authOK()
		f.ready()
		f.extended()
		time.Sleep(2 * time.Second) // never answers
	})
	c, err := Dial(ctxT(t), srv.cfg())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Query(ctx, "SELECT pg_sleep(60)", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	if !c.Broken() {
		t.Fatal("a connection interrupted mid-query must be broken")
	}
	select {
	case k := <-cancelled:
		if k != [2]uint32{4242, 777} {
			t.Fatalf("cancel request key = %v", k)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no CancelRequest reached the server")
	}
}

func TestContextCancelInterruptsABlockedRead(t *testing.T) {
	srv := newFakeServer(t, func(f *fakeConn) {
		f.startup()
		f.authOK()
		f.ready()
		f.extended()
		time.Sleep(2 * time.Second)
	})
	c, err := Dial(ctxT(t), srv.cfg())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	if _, err := c.Query(ctx, "SELECT 1", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
}

func TestAliveSeesAClosedServer(t *testing.T) {
	closeNow := make(chan struct{})
	srv := newFakeServer(t, func(f *fakeConn) {
		f.startup()
		f.authOK()
		f.ready()
		<-closeNow
	})
	c, err := Dial(ctxT(t), srv.cfg())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.Alive() {
		t.Fatal("an idle open connection is alive")
	}
	close(closeNow)
	deadline := time.Now().Add(2 * time.Second)
	for c.Alive() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if c.Alive() {
		t.Fatal("a connection the server closed is not alive")
	}
}

func TestSplitTag(t *testing.T) {
	for _, c := range []struct {
		tag, cmd string
		n        int64
		has      bool
	}{
		{"SELECT 3", "SELECT", 3, true},
		{"INSERT 0 5", "INSERT", 5, true},
		{"UPDATE 0", "UPDATE", 0, true},
		{"DELETE 12", "DELETE", 12, true},
		{"CREATE TABLE", "CREATE", 0, false},
		{"DO", "DO", 0, false},
		{"BEGIN", "BEGIN", 0, false},
		{"", "", 0, false},
	} {
		cmd, n := splitTag(c.tag)
		if cmd != c.cmd || (n != nil) != c.has || (n != nil && *n != c.n) {
			t.Errorf("splitTag(%q) = %q, %v", c.tag, cmd, n)
		}
	}
}
