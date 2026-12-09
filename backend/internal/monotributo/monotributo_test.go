package monotributo

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// page builds a page shaped like ARCA's categories page from a table, with
// an older table inside an HTML comment (which must be ignored).
func page(t Table, vigencia string) string {
	money := func(v float64) string {
		s := fmt.Sprintf("%.2f", v)
		ent, dec := s[:len(s)-3], s[len(s)-2:]
		var b strings.Builder
		for i, r := range ent {
			if i > 0 && (len(ent)-i)%3 == 0 {
				b.WriteByte('.')
			}
			b.WriteRune(r)
		}
		return "$" + b.String() + "," + dec
	}
	var rows strings.Builder
	for _, c := range t.Categories {
		// Same shape as ARCA's: row header, cells tagged with headers ids, and a
		// commented-out column.
		fmt.Fprintf(&rows, `<tr><th id="th_%[1]s_t15" scope="row">%[1]s</th><td headers="th_%[1]s_t15 th_ing_br_t15">%[2]s </td>`+
			`<!-- <td headers="th_%[1]s_t15 th_act_t15">No excluida</td> --><td headers="th_%[1]s_t15 th_sup_af_t15">Hasta 30 m&sup2;</td>`+
			`<td headers="th_%[1]s_t15 th_alq_t15">$1,00</td>`+
			`<td headers="th_%[1]s_t15 th_imp_int_t15 th_imp_int_loc_t15">%[3]s</td><td headers="th_%[1]s_t15 th_imp_int_t15 th_imp_int_ven_t15">%[4]s</td>`+
			`<td headers="th_%[1]s_t15 th_ap_sipa_t15">%[5]s</td><td headers="th_%[1]s_t15 th_ap_obra_soc_t15">%[6]s</td>`+
			`<td headers="th_%[1]s_t15 th_total_t15 th_total_loc_t15">%[7]s</td><td headers="th_%[1]s_t15 th_total_t15 th_total_ven_t15">%[8]s</td></tr>`,
			c.Letra, money(c.TopeAnual), money(c.ImpServicios), money(c.ImpBienes), money(c.SIPA), money(c.ObraSocial), money(c.TotalServicios), money(c.TotalBienes))
	}
	return `<html><body>
<!-- VIGENTES DESDE 01/07/2022 <div>Valores de aplicación desde el 1/07/2022</div><table><tr><td>A</td><td>$1,00</td></tr></table> -->
<div id="vigentes">Valores de aplicaci&oacute;n desde el ` + vigencia + `</div>
<table><caption>Cuadro de categorías</caption>
<tr><th>Categ.</th><th>Ingresos brutos</th><th colspan="11">…</th></tr>` + rows.String() + `</table></body></html>`
}

func TestParseARCAPage(t *testing.T) {
	got, err := ParseARCAPage(page(Embedded, "1/08/2026"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ValidFrom != "2026-08-01" || len(got.Categories) != 11 {
		t.Fatalf("%s %d", got.ValidFrom, len(got.Categories))
	}
	for i, c := range got.Categories {
		if c != Embedded.Categories[i] {
			t.Errorf("%s: %+v != %+v", c.Letra, c, Embedded.Categories[i])
		}
	}
}

func TestParseARCAPageRejectsInconsistentTables(t *testing.T) {
	bad := Embedded
	bad.Categories = append([]Category(nil), Embedded.Categories...)
	bad.Categories[3].TotalServicios += 100 // total != components
	if _, err := ParseARCAPage(page(bad, "1/02/2027")); err == nil {
		t.Fatal("totales inconsistentes: debía fallar")
	}
	short := Embedded
	short.Categories = Embedded.Categories[:10]
	if _, err := ParseARCAPage(page(short, "1/02/2027")); err == nil {
		t.Fatal("faltan categorías: debía fallar")
	}
	if _, err := ParseARCAPage("<html>otra cosa</html>"); err == nil {
		t.Fatal("página sin tabla: debía fallar")
	}
}

func TestSetCurrentKeepsNewest(t *testing.T) {
	t.Cleanup(func() { current.Store(&Embedded) })
	newer := Embedded
	newer.ValidFrom = "2027-02-01"
	newer.Categories = append([]Category(nil), Embedded.Categories...)
	newer.Categories[3].TopeAnual = 31_000_000
	if !SetCurrent(&newer) {
		t.Fatal("la tabla nueva debía aplicarse")
	}
	if c, _ := Lookup("D"); c.TopeAnual != 31_000_000 {
		t.Fatalf("Lookup no usa la tabla nueva: %v", c.TopeAnual)
	}
	if SetCurrent(&Embedded) {
		t.Fatal("una tabla más vieja no debía reemplazar a la actual")
	}
}

// Run with ARCA_CATEGORIAS_HTML=/ruta/categorias.html to check a saved copy
// of the real page.
func TestParseRealPage(t *testing.T) {
	path := os.Getenv("ARCA_CATEGORIAS_HTML")
	if path == "" {
		t.Skip("ARCA_CATEGORIAS_HTML no definido")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseARCAPage(string(b))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("vigente desde %s, D tope %.2f", got.ValidFrom, got.Categories[3].TopeAnual)
}
