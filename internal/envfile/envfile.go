package envfile

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var validEnvKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type envLine struct {
	raw string
	key string
}

func Path() string {
	if p := os.Getenv("T12_ENV_FILE"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "t12", "env")
}

func readChecked(path string) ([]envLine, map[string]string, error) {
	if path == "" {
		return nil, map[string]string{}, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, map[string]string{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, nil, fmt.Errorf("%s holds credentials but others can read it (mode %v): chmod 600 %s", path, info.Mode().Perm(), path)
	}
	var lines []envLine
	values := map[string]string{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		raw := sc.Text()
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			lines = append(lines, envLine{raw: raw})
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || strings.ContainsAny(key, " \t") {
			return nil, nil, fmt.Errorf("%s:%d: not KEY=value", path, n)
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' && value[len(value)-1] == '"' || value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
		lines = append(lines, envLine{raw: raw, key: key})
		if _, exists := values[key]; !exists {
			values[key] = value
		}
	}
	if err := sc.Err(); err != nil {
		return nil, nil, err
	}
	return lines, values, nil
}

func ReadMap(path string) (map[string]string, error) {
	_, values, err := readChecked(path)
	return values, err
}

func Load(path string) error {
	values, err := ReadMap(path)
	if err != nil {
		return err
	}
	for key, value := range values {
		if _, set := os.LookupEnv(key); !set {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func formatValue(val string) (string, error) {
	if strings.ContainsAny(val, "\n\r\x00") {
		return "", errors.New("envfile value cannot contain newlines or null bytes")
	}
	if val == "" {
		return "", nil
	}
	hasDQ := strings.Contains(val, `"`)
	hasSQ := strings.Contains(val, `'`)
	if hasDQ && hasSQ {
		return "", errors.New("envfile value cannot contain both single and double quotes")
	}
	if hasDQ {
		return "'" + val + "'", nil
	}
	if hasSQ || strings.ContainsAny(val, " \t#") {
		return `"` + val + `"`, nil
	}
	return val, nil
}

func Update(path string, set map[string]string, unset []string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("envfile path is empty")
	}
	formatted := make(map[string]string, len(set))
	for k, v := range set {
		if !validEnvKey.MatchString(k) {
			return fmt.Errorf("invalid envfile key %q", k)
		}
		fv, err := formatValue(v)
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		formatted[k] = fv
	}
	drop := make(map[string]bool, len(unset))
	for _, k := range unset {
		if !validEnvKey.MatchString(k) {
			return fmt.Errorf("invalid envfile key %q", k)
		}
		if _, overriding := set[k]; !overriding {
			drop[k] = true
		}
	}
	lines, _, err := readChecked(path)
	if err != nil {
		return err
	}
	handled := make(map[string]bool, len(formatted))
	var out []string
	for _, ln := range lines {
		if ln.key == "" {
			out = append(out, ln.raw)
			continue
		}
		if drop[ln.key] {
			continue
		}
		if fv, ok := formatted[ln.key]; ok {
			if handled[ln.key] {
				continue
			}
			handled[ln.key] = true
			out = append(out, ln.key+"="+fv)
			continue
		}
		out = append(out, ln.raw)
	}
	var appendKeys []string
	for k := range formatted {
		if !handled[k] {
			appendKeys = append(appendKeys, k)
		}
	}
	slices.Sort(appendKeys)
	for _, k := range appendKeys {
		out = append(out, k+"="+formatted[k])
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	body := strings.Join(out, "\n")
	if body != "" {
		body += "\n"
	}
	return store.AtomicWrite(path, []byte(body), 0o600)
}

func SyncProcess(set map[string]string, unset []string) error {
	for _, k := range unset {
		if _, overriding := set[k]; overriding {
			continue
		}
		if err := os.Unsetenv(k); err != nil {
			return err
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if err := os.Setenv(k, set[k]); err != nil {
			return err
		}
	}
	return nil
}

func MaskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if s == "" {
		return ""
	}
	if len(s) >= 8 {
		return "••••" + s[len(s)-4:]
	}
	return "••••"
}
