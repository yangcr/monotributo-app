package envfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	in := "\uFEFF# comentario\n\nA=1\nexport B = dos \nC=\"con # numeral\\n y \\\"comillas\\\"\"\nD='literal \\n'\nE=valor # comentario\nF=\nG=a=b\n"
	got, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "1", "B": "dos", "C": "con # numeral\n y \"comillas\"", "D": `literal \n`, "E": "valor", "F": "", "G": "a=b"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, quería %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("claves de más: %v", got)
	}
	for _, bad := range []string{"SIN_IGUAL", "MAL CLAVE=1", "X=\"sin cerrar"} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("%q debía fallar", bad)
		}
	}
}

func TestLoadDoesNotOverride(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte("ZZ_ENVFILE_A=archivo\nZZ_ENVFILE_B=archivo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZZ_ENVFILE_A", "shell")
	os.Unsetenv("ZZ_ENVFILE_B")
	t.Cleanup(func() { os.Unsetenv("ZZ_ENVFILE_B") })
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ZZ_ENVFILE_A") != "shell" || os.Getenv("ZZ_ENVFILE_B") != "archivo" {
		t.Fatalf("A=%q B=%q", os.Getenv("ZZ_ENVFILE_A"), os.Getenv("ZZ_ENVFILE_B"))
	}
}
