// Package envfile loads KEY=VALUE files (".env") into the process
// environment. Variables already set in the environment win, so a value from
// the shell or from Docker's env_file always overrides the file.
//
// Syntax: one KEY=VALUE per line; blank lines and lines starting with # are
// ignored; an optional "export " prefix is accepted; values may be wrapped in
// single or double quotes (double quotes understand \n, \" and \\); an
// unquoted value ends at " #" (inline comment).
package envfile

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// Parse reads the file format described in the package doc.
func Parse(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if n == 1 {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.ContainsAny(k, " \t") {
			return nil, fmt.Errorf("línea %d: se esperaba CLAVE=valor", n)
		}
		val, err := value(strings.TrimSpace(v))
		if err != nil {
			return nil, fmt.Errorf("línea %d (%s): %w", n, k, err)
		}
		out[k] = val
	}
	return out, sc.Err()
}

func value(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	switch q := v[0]; q {
	case '"', '\'':
		end := closingQuote(v, q)
		if end < 0 {
			return "", fmt.Errorf("falta cerrar la comilla %c", q)
		}
		s := v[1:end]
		if q == '"' {
			s = strings.NewReplacer(`\n`, "\n", `\"`, `"`, `\\`, `\`).Replace(s)
		}
		return s, nil
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v), nil
}

func closingQuote(v string, q byte) int {
	for i := 1; i < len(v); i++ {
		if v[i] == '\\' && q == '"' {
			i++
			continue
		}
		if v[i] == q {
			return i
		}
	}
	return -1
}

// Load reads path and sets every variable that is not already present in the
// environment. It returns the names it set.
func Load(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	vars, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var set []string
	for k, v := range vars {
		if _, exists := os.LookupEnv(k); exists {
			continue
		}
		if err := os.Setenv(k, v); err != nil {
			return nil, err
		}
		set = append(set, k)
	}
	return set, nil
}
