// Command cageprobe is what the cage tests run inside the cage: it tries one
// forbidden thing and reports what the kernel said, as JSON on stdout.
//
//	cageprobe write JSON   JSON is [[name, path, "w"|"a", payload], ...]
//	cageprobe tcp ADDR     connect to a TCP address
//	cageprobe unix PATH    connect to a unix socket
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"time"
)

func report(v any) {
	_ = json.NewEncoder(os.Stdout).Encode(v)
}

func outcome(err error) string {
	if err != nil {
		return "denied: " + err.Error()
	}
	return "ok"
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: cageprobe write|tcp|unix ARG")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "write":
		var vectors [][4]string
		if err := json.Unmarshal([]byte(os.Args[2]), &vectors); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		out := map[string]string{}
		for _, v := range vectors {
			flag := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
			if v[2] == "a" {
				flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
			}
			f, err := os.OpenFile(v[1], flag, 0o644)
			if err == nil {
				_, err = f.WriteString(v[3])
				f.Close()
			}
			out[v[0]] = outcome(err)
		}
		report(out)
	case "tcp", "unix":
		conn, err := net.DialTimeout(os.Args[1], os.Args[2], 2*time.Second)
		if err == nil {
			conn.Close()
		}
		report(map[string]string{os.Args[1]: outcome(err)})
	}
}
