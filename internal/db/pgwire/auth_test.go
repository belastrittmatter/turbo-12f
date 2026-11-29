package pgwire

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// RFC 7677 section 3 example exchange (user "user", password "pencil"). The client under test sends an empty n=
// (Postgres ignores it), so the test restores the RFC's client-first-message-bare to reproduce the RFC's proof.
func TestScramMatchesRFC7677Vector(t *testing.T) {
	sc := newScramClientNonce("pencil", "rOprNGfwEbeRWgbNEkqO")
	if got := sc.first(); got != "n,,n=,r=rOprNGfwEbeRWgbNEkqO" {
		t.Fatalf("client-first = %q", got)
	}
	sc.clientFirst = "n=user,r=rOprNGfwEbeRWgbNEkqO"
	final, err := sc.next("r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096")
	if err != nil {
		t.Fatal(err)
	}
	const want = "c=biws,r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,p=dHzbZapWIk4jUhN+Ute9ytag9zjfMHgsqmmiz7AndVQ="
	if final != want {
		t.Fatalf("client-final = %q\nwant           %q", final, want)
	}
	if err := sc.verify("v=6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4="); err != nil {
		t.Fatalf("the RFC's server signature was refused: %v", err)
	}
	if err := sc.verify("v=" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))); err == nil {
		t.Fatal("a wrong server signature was accepted")
	}
	if err := sc.verify("e=invalid-proof"); err == nil || !strings.Contains(err.Error(), "invalid-proof") {
		t.Fatalf("server error = %v", err)
	}
}

func TestScramRefusesBadServerFirst(t *testing.T) {
	for name, msg := range map[string]string{
		"nonce not extended": "r=other,s=c2FsdA==,i=4096",
		"nonce equal":        "r=cn,s=c2FsdA==,i=4096",
		"bad salt":           "r=cnxyz,s=!!!,i=4096",
		"zero iterations":    "r=cnxyz,s=c2FsdA==,i=0",
		"not a number":       "r=cnxyz,s=c2FsdA==,i=x",
		"extension":          "m=ext,r=cnxyz,s=c2FsdA==,i=4096",
	} {
		if _, err := newScramClientNonce("pw", "cn").next(msg); err == nil {
			t.Errorf("%s: accepted %q", name, msg)
		}
	}
}

func TestMD5PasswordVector(t *testing.T) {
	if got := md5Password("alice", "secret", []byte{1, 2, 3, 4}); got != "md598a0412b9c31436fc53776e863350083" {
		t.Fatalf("md5 password = %s", got)
	}
}

func readPassword(t *testing.T, f *fakeConn) string {
	t.Helper()
	typ, body := f.read()
	if typ != 'p' {
		t.Errorf("expected a password message, got %q", typ)
		return ""
	}
	return string(body[:indexNul(body)])
}

func TestCleartextAndMD5Auth(t *testing.T) {
	srv := newFakeServer(t, func(f *fakeConn) {
		_, kv, _ := f.startup()
		switch kv["user"] {
		case "alice":
			f.write('R', be32(3))
			if got := readPassword(t, f); got != "pw" {
				t.Errorf("cleartext password = %q", got)
			}
		case "bob":
			f.write('R', be32(5), []byte{1, 2, 3, 4})
			if got := readPassword(t, f); got != md5Password("bob", "pw", []byte{1, 2, 3, 4}) {
				t.Errorf("md5 password = %q", got)
			}
		}
		f.authOK()
		f.ready()
		f.read()
	})
	for _, user := range []string{"alice", "bob"} {
		cfg := srv.cfg()
		cfg.User = user
		c, err := Dial(ctxT(t), cfg)
		if err != nil {
			t.Fatalf("%s: %v", user, err)
		}
		c.Close()
	}
}

// scramServer is the server half, written the way Postgres does it: it holds the stored/server keys derived from
// the password and checks the client's proof against them.
func scramServer(t *testing.T, f *fakeConn, password string, tamperSignature bool) {
	t.Helper()
	f.write('R', be32(10), cs("SCRAM-SHA-256"), []byte{0})
	typ, body := f.read()
	if typ != 'p' {
		t.Errorf("SASLInitialResponse: got %q", typ)
		return
	}
	mech := body[:indexNul(body)]
	if string(mech) != "SCRAM-SHA-256" {
		t.Errorf("mechanism = %q", mech)
	}
	rest := body[len(mech)+1:]
	n := int(int32(uint32(rest[0])<<24 | uint32(rest[1])<<16 | uint32(rest[2])<<8 | uint32(rest[3])))
	clientFirst := string(rest[4:])
	if n != len(clientFirst) || !strings.HasPrefix(clientFirst, "n,,n=,r=") {
		t.Errorf("client-first = %q (declared length %d)", clientFirst, n)
		return
	}
	bare := strings.TrimPrefix(clientFirst, "n,,")
	cnonce := strings.TrimPrefix(bare, "n=,r=")
	salt := []byte("0123456789abcdef")
	const iter = 4096
	nonce := cnonce + "SERVERPART"
	serverFirst := "r=" + nonce + ",s=" + base64.StdEncoding.EncodeToString(salt) + ",i=4096"
	f.write('R', be32(11), []byte(serverFirst))
	typ, body = f.read()
	if typ != 'p' {
		t.Errorf("SASLResponse: got %q", typ)
		return
	}
	clientFinal := string(body)
	withoutProof, proofB64, _ := strings.Cut(clientFinal, ",p=")
	if withoutProof != "c=biws,r="+nonce {
		t.Errorf("client-final-without-proof = %q", withoutProof)
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, iter, 32)
	if err != nil {
		t.Fatal(err)
	}
	clientKey := hmacSHA256(salted, []byte("Client Key"))
	storedKey := sha256.Sum256(clientKey)
	authMessage := bare + "," + serverFirst + "," + withoutProof
	sig := hmacSHA256(storedKey[:], []byte(authMessage))
	proof, _ := base64.StdEncoding.DecodeString(proofB64)
	recovered := make([]byte, len(proof))
	for i := range proof {
		recovered[i] = proof[i] ^ sig[i]
	}
	got := sha256.Sum256(recovered)
	if got != storedKey {
		f.write('E', errFields('S', "FATAL", 'C', "28P01", 'M', `password authentication failed for user "alice"`))
		return
	}
	serverSig := hmacSHA256(hmacSHA256(salted, []byte("Server Key")), []byte(authMessage))
	if tamperSignature {
		serverSig[0] ^= 0xff
	}
	f.write('R', be32(12), []byte("v="+base64.StdEncoding.EncodeToString(serverSig)))
	f.authOK()
	f.ready()
	f.read()
}

func TestScramEndToEnd(t *testing.T) {
	srv := newFakeServer(t, func(f *fakeConn) {
		_, kv, _ := f.startup()
		scramServer(t, f, "pw", kv["user"] == "mallory")
	})
	if c, err := Dial(ctxT(t), srv.cfg()); err != nil {
		t.Fatalf("correct password: %v", err)
	} else {
		c.Close()
	}

	cfg := srv.cfg()
	cfg.Password = "wrong"
	_, err := Dial(ctxT(t), cfg)
	var pe *Error
	if !errors.As(err, &pe) || pe.Code != "28P01" {
		t.Fatalf("wrong password: %v, want SQLSTATE 28P01", err)
	}

	cfg = srv.cfg()
	cfg.User = "mallory"
	if _, err := Dial(ctxT(t), cfg); err == nil || !strings.Contains(err.Error(), "does not know the password") {
		t.Fatalf("forged server signature: %v", err)
	}
}

func TestUnsupportedAuthentication(t *testing.T) {
	srv := newFakeServer(t, func(f *fakeConn) {
		f.startup()
		f.write('R', be32(7)) // GSS
	})
	if _, err := Dial(ctxT(t), srv.cfg()); err == nil || !strings.Contains(err.Error(), "unsupported authentication request 7") {
		t.Fatalf("err = %v", err)
	}
	srv = newFakeServer(t, func(f *fakeConn) {
		f.startup()
		f.write('R', be32(10), cs("SCRAM-SHA-256-PLUS"), []byte{0})
	})
	if _, err := Dial(ctxT(t), srv.cfg()); err == nil || !strings.Contains(err.Error(), "no SASL mechanism") {
		t.Fatalf("err = %v", err)
	}
}
