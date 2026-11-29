package cli

import (
	"bufio"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

func init() {
	commands["access"] = command{"list|set-password|set-tailscale|bootstrap [--home DIR] [--email EMAIL] [--password PASS] [--operator] [--login LOGIN] [--url URL]", cmdAccess}
}

func cmdAccess(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	verb := args[0]
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	email := set.String("email", "", "account email address")
	password := set.String("password", "", "new password (reads one line from stdin when omitted)")
	operator := set.Bool("operator", false, "grant or keep the Operator role")
	login := set.String("login", "", "Tailscale login name (empty clears it)")
	baseURL := set.String("url", "http://127.0.0.1:8790", "bootstrap: base URL of t12 ui")
	if err := parse(set, args[1:]); err != nil {
		return err
	}
	pw := *password
	switch verb {
	case "list", "bootstrap":
	case "set-password":
		if strings.TrimSpace(*email) == "" {
			fmt.Fprintln(e.stderr, "t12: --email is required")
			return errUsage
		}
		if pw == "" {
			var err error
			pw, err = readPassword(e.Stdin, e.stderr)
			if err != nil {
				return err
			}
			if pw == "" {
				return errors.New("pass --password or pipe the password on stdin")
			}
		}
	case "set-tailscale":
		if strings.TrimSpace(*email) == "" {
			fmt.Fprintln(e.stderr, "t12: --email is required")
			return errUsage
		}
	default:
		set.Usage()
		return errUsage
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	acc := access.Open(h.DB)
	switch verb {
	case "list":
		st, err := acc.Read()
		if err != nil {
			return err
		}
		users := slices.Clone(st.Users)
		slices.SortFunc(users, func(a, b access.User) int { return cmp.Compare(a.Email, b.Email) })
		for _, u := range users {
			role := "member"
			if u.Operator {
				role = "operator"
			}
			pw := "password:no"
			if u.HasPassword() {
				pw = "password:yes"
			}
			ts := ""
			if u.Tailscale != "" {
				ts = "\ttailscale:" + u.Tailscale
			}
			fmt.Fprintf(e.stdout, "%s\t%s\t%s%s\n", u.Email, role, pw, ts)
		}
		return nil
	case "set-password":
		if err := h.WithActivity(func() error { return acc.SetPasswordFromShell(*email, pw, *operator) }); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "password updated for %s\n", access.Normalize(*email))
		return nil
	case "set-tailscale":
		if err := h.WithActivity(func() error { return acc.SetTailscaleFromShell(*email, *login) }); err != nil {
			return err
		}
		if strings.TrimSpace(*login) == "" {
			fmt.Fprintf(e.stdout, "tailscale login cleared for %s\n", access.Normalize(*email))
		} else {
			fmt.Fprintf(e.stdout, "tailscale login %s linked to %s\n", access.Normalize(*login), access.Normalize(*email))
		}
		return nil
	case "bootstrap":
		var t string
		if err := h.WithActivity(func() error {
			var err error
			t, err = acc.Bootstrap()
			return err
		}); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "%s/link?b=1&t=%s\n(it works once, for 15 minutes)\n", strings.TrimRight(*baseURL, "/"), t)
		return nil
	}
	return nil
}

func readPassword(r io.Reader, stderr io.Writer) (string, error) {
	if r != nil {
		line, err := bufio.NewReader(r).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	info, err := os.Stdin.Stat()
	if err == nil && info.Mode()&os.ModeCharDevice != 0 {
		fmt.Fprint(stderr, "Password: ")
		off := exec.Command("stty", "-echo")
		off.Stdin = os.Stdin
		if err := off.Run(); err != nil {
			return "", errors.New("cannot disable terminal echo; pass --password or pipe the password on stdin")
		}
		defer func() {
			on := exec.Command("stty", "echo")
			on.Stdin = os.Stdin
			_ = on.Run()
			fmt.Fprintln(stderr)
		}()
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
