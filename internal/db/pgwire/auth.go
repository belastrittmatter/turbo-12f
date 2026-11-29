package pgwire

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Authentication request codes (the Int32 after the 'R' message tag).
const (
	authOK          = 0
	authCleartext   = 3
	authMD5         = 5
	authSASL        = 10
	authSASLContine = 11
	authSASLFinal   = 12
)

const scramMechanism = "SCRAM-SHA-256"

// authenticate answers the server's authentication requests until it says AuthenticationOk.
func (c *Conn) authenticate() error {
	var sc *scramClient
	for {
		typ, body, err := c.readMsg()
		if err != nil {
			return err
		}
		switch typ {
		case 'E':
			return parseError(body)
		case 'N':
			continue
		case 'R':
		default:
			return fmt.Errorf("pgwire: unexpected %q message during authentication", typ)
		}
		if len(body) < 4 {
			return errors.New("pgwire: short authentication message")
		}
		switch code := binary.BigEndian.Uint32(body); code {
		case authOK:
			return nil
		case authCleartext:
			if err := c.sendPassword(c.cfg.Password); err != nil {
				return err
			}
		case authMD5:
			if len(body) < 8 {
				return errors.New("pgwire: short md5 authentication message")
			}
			if err := c.sendPassword(md5Password(c.cfg.User, c.cfg.Password, body[4:8])); err != nil {
				return err
			}
		case authSASL:
			if !hasMechanism(body[4:], scramMechanism) {
				return fmt.Errorf("pgwire: server offers no SASL mechanism this client supports (want %s)", scramMechanism)
			}
			sc = newScramClient(c.cfg.Password)
			first := sc.first()
			var m msgBuf
			m.start('p')
			m.cstring(scramMechanism)
			m.int32(int32(len(first)))
			m.bytes([]byte(first))
			if err := c.send(m.finish()); err != nil {
				return err
			}
		case authSASLContine:
			if sc == nil {
				return errors.New("pgwire: SASLContinue without SASL start")
			}
			final, err := sc.next(string(body[4:]))
			if err != nil {
				return err
			}
			var m msgBuf
			m.start('p')
			m.bytes([]byte(final))
			if err := c.send(m.finish()); err != nil {
				return err
			}
		case authSASLFinal:
			if sc == nil {
				return errors.New("pgwire: SASLFinal without SASL start")
			}
			if err := sc.verify(string(body[4:])); err != nil {
				return err
			}
		default:
			return fmt.Errorf("pgwire: unsupported authentication request %d (supported: trust, password, md5, %s)", code, scramMechanism)
		}
	}
}

func (c *Conn) sendPassword(pw string) error {
	var m msgBuf
	m.start('p')
	m.cstring(pw)
	return c.send(m.finish())
}

func hasMechanism(list []byte, want string) bool {
	for _, m := range strings.Split(string(list), "\x00") {
		if m == want {
			return true
		}
	}
	return false
}

// md5Password is "md5" + md5(md5(password + user) + salt), hex.
func md5Password(user, password string, salt []byte) string {
	inner := md5.Sum([]byte(password + user))
	h := md5.New()
	h.Write([]byte(hex.EncodeToString(inner[:])))
	h.Write(salt)
	return "md5" + hex.EncodeToString(h.Sum(nil))
}

// scramClient is the client half of SCRAM-SHA-256 (RFC 5802 / 7677) without channel binding. Postgres ignores the
// user name inside the SCRAM exchange (it uses the startup one), so the client sends an empty n=.
type scramClient struct {
	password     string
	nonce        string
	clientFirst  string // client-first-message-bare
	serverFirst  string
	authMessage  string
	saltedPasswd []byte
}

func newScramClient(password string) *scramClient {
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return newScramClientNonce(password, base64.StdEncoding.EncodeToString(raw[:]))
}

func newScramClientNonce(password, nonce string) *scramClient {
	return &scramClient{password: password, nonce: nonce, clientFirst: "n=,r=" + nonce}
}

// first is the client-first-message, with the "n,," GS2 header (no channel binding).
func (s *scramClient) first() string { return "n,," + s.clientFirst }

// next consumes the server-first-message and returns the client-final-message.
func (s *scramClient) next(serverFirst string) (string, error) {
	s.serverFirst = serverFirst
	var nonce, salt string
	var iter int
	for _, part := range strings.Split(serverFirst, ",") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch k {
		case "r":
			nonce = v
		case "s":
			salt = v
		case "i":
			n, err := strconv.Atoi(v)
			if err != nil {
				return "", errors.New("pgwire: bad SCRAM iteration count")
			}
			iter = n
		case "m":
			return "", errors.New("pgwire: SCRAM server requires an extension this client does not support")
		}
	}
	if !strings.HasPrefix(nonce, s.nonce) || len(nonce) == len(s.nonce) {
		return "", errors.New("pgwire: SCRAM server nonce does not extend the client nonce")
	}
	saltBytes, err := base64.StdEncoding.DecodeString(salt)
	if err != nil || len(saltBytes) == 0 {
		return "", errors.New("pgwire: bad SCRAM salt")
	}
	if iter < 1 || iter > 10_000_000 {
		return "", errors.New("pgwire: bad SCRAM iteration count")
	}
	s.saltedPasswd, err = pbkdf2.Key(sha256.New, s.password, saltBytes, iter, sha256.Size)
	if err != nil {
		return "", err
	}
	withoutProof := "c=biws,r=" + nonce // biws = base64("n,,")
	s.authMessage = s.clientFirst + "," + serverFirst + "," + withoutProof
	clientKey := hmacSHA256(s.saltedPasswd, []byte("Client Key"))
	storedKey := sha256.Sum256(clientKey)
	sig := hmacSHA256(storedKey[:], []byte(s.authMessage))
	proof := make([]byte, len(clientKey))
	for i := range proof {
		proof[i] = clientKey[i] ^ sig[i]
	}
	return withoutProof + ",p=" + base64.StdEncoding.EncodeToString(proof), nil
}

// verify checks the server-final-message: the server proves it knows the password too.
func (s *scramClient) verify(serverFinal string) error {
	if s.saltedPasswd == nil {
		return errors.New("pgwire: SCRAM final message before the exchange")
	}
	for _, part := range strings.Split(serverFinal, ",") {
		if e, ok := strings.CutPrefix(part, "e="); ok {
			return fmt.Errorf("pgwire: SCRAM authentication failed: %s", e)
		}
	}
	v, ok := strings.CutPrefix(serverFinal, "v=")
	if !ok {
		return errors.New("pgwire: SCRAM final message has no server signature")
	}
	got, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return errors.New("pgwire: bad SCRAM server signature")
	}
	serverKey := hmacSHA256(s.saltedPasswd, []byte("Server Key"))
	want := hmacSHA256(serverKey, []byte(s.authMessage))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return errors.New("pgwire: SCRAM server signature does not match: the server does not know the password")
	}
	return nil
}

func hmacSHA256(key, msg []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return h.Sum(nil)
}
