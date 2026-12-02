package neonlocal

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

type connSpec struct {
	User, Password, Database string
	Params                   map[string]string
}

func (s connSpec) key() string {
	return strings.Join([]string{s.User, s.Password, s.Database, s.Params["options"], s.Params["application_name"]}, "\x00")
}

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

func localHost(host string) bool {
	if host == "" || strings.HasPrefix(host, "/") || strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func LocalAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && localHost(host)
}
