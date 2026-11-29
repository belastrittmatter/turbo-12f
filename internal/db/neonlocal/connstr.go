package neonlocal

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// connSpec is what the shim takes from a Neon-Connection-String: who to log in as, to which database, and the
// startup options. The URL's host and port are only checked, never dialled: the shim has one upstream.
type connSpec struct {
	User, Password, Database string
	Params                   map[string]string // startup parameters (options, application_name)
}

// key is the pool key: connections are shared only between requests that logged in the same way.
func (s connSpec) key() string {
	return strings.Join([]string{s.User, s.Password, s.Database, s.Params["options"], s.Params["application_name"]}, "\x00")
}

// parseConnString reads postgres://user:password@host[:port]/database?options=…&application_name=…. sslmode,
// channel_binding and the like are accepted and ignored (the shim talks to a local server without TLS).
func parseConnString(raw string) (connSpec, error) {
	var s connSpec
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return s, errors.New("Neon-Connection-String is not a postgres:// URL")
	}
	if !localHost(u.Hostname()) {
		return s, fmt.Errorf("Neon-Connection-String names host %q: the local shim serves only this machine's database (localhost, 127.0.0.1, ::1 or a socket folder); is DATABASE_URL being used instead of T12_TEST_DATABASE_URL?", u.Hostname())
	}
	s.User = u.User.Username()
	s.Password, _ = u.User.Password()
	if s.User == "" {
		return s, errors.New("Neon-Connection-String has no user")
	}
	s.Database = strings.TrimPrefix(u.Path, "/")
	if s.Database == "" {
		s.Database = s.User
	}
	q := u.Query()
	s.Params = map[string]string{}
	for _, k := range []string{"options", "application_name"} {
		if v := q.Get(k); v != "" {
			s.Params[k] = v
		}
	}
	return s, nil
}

// localHost reports whether host is this machine: empty (socket), localhost, a loopback IP, or a socket folder.
func localHost(host string) bool {
	if host == "" || strings.HasPrefix(host, "/") || strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// LocalAddr reports whether a host:port TCP address names this machine.
func LocalAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && localHost(host)
}
