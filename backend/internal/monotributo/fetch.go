package monotributo

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	reComment  = regexp.MustCompile(`(?s)<!--.*?-->`)
	reVigencia = regexp.MustCompile(`(?i)desde el\s+(\d{1,2})/(\d{1,2})/(\d{4})`)
	reTable    = regexp.MustCompile(`(?is)<table\b.*?</table>`)
	reRow      = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr>`)
	reCell     = regexp.MustCompile(`(?is)<t[dh]\b([^>]*)>(.*?)</t[dh]>`)
	reHeaders  = regexp.MustCompile(`(?i)\bheaders="([^"]*)"`)
	reSuffix   = regexp.MustCompile(`_t\d+$`)
	reTag      = regexp.MustCompile(`(?s)<[^>]+>`)
	reSpace    = regexp.MustCompile(`\s+`)
)

// Columns are identified by the ids in each cell's headers attribute (the
// _tNN suffix changes between tables), not by position: ARCA comments out
// columns now and then.
const (
	hTope = "th_ing_br"
	hImpS = "th_imp_int_loc"
	hImpB = "th_imp_int_ven"
	hSIPA = "th_ap_sipa"
	hOS   = "th_ap_obra_soc"
	hTotS = "th_total_loc"
	hTotB = "th_total_ven"
)

// ParseARCAPage extracts the current table from ARCA's categories page
// (https://www.arca.gob.ar/monotributo/categorias.asp). Older tables in HTML
// comments are ignored. The result is validated.
func ParseARCAPage(page string) (*Table, error) {
	page = reComment.ReplaceAllString(page, "")
	// The current table follows "Valores de aplicación desde el D/M/YYYY".
	loc := reVigencia.FindStringSubmatchIndex(page)
	if loc == nil {
		return nil, errors.New("no se encontró la fecha de vigencia (\"desde el d/m/aaaa\")")
	}
	m := reVigencia.FindStringSubmatch(page)
	d, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	y, _ := strconv.Atoi(m[3])
	from := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if from.Day() != d || int(from.Month()) != mo {
		return nil, fmt.Errorf("fecha de vigencia inválida: %s", m[0])
	}
	tbl := reTable.FindString(page[loc[1]:])
	if tbl == "" {
		return nil, errors.New("no se encontró la tabla de categorías")
	}
	t := &Table{ValidFrom: from.Format("2006-01-02"), Source: TableSource}
	for _, row := range reRow.FindAllStringSubmatch(tbl, -1) {
		cells := reCell.FindAllStringSubmatch(row[1], -1)
		if len(cells) == 0 {
			continue
		}
		letra := cellText(cells[0][2])
		if len(letra) != 1 || letra < "A" || letra > "Z" {
			continue // header rows
		}
		vals := map[string]string{}
		for _, c := range cells[1:] {
			h := reHeaders.FindStringSubmatch(c[1])
			if h == nil {
				continue
			}
			for _, id := range strings.Fields(h[1]) {
				vals[reSuffix.ReplaceAllString(id, "")] = cellText(c[2])
			}
		}
		cat := Category{Letra: letra}
		for _, f := range []struct {
			id  string
			dst *float64
		}{
			{hTope, &cat.TopeAnual}, {hImpS, &cat.ImpServicios}, {hImpB, &cat.ImpBienes}, {hSIPA, &cat.SIPA},
			{hOS, &cat.ObraSocial}, {hTotS, &cat.TotalServicios}, {hTotB, &cat.TotalBienes},
		} {
			raw, ok := vals[f.id]
			if !ok {
				return nil, fmt.Errorf("categoría %s: falta la columna %s", letra, f.id)
			}
			v, err := parseARS(raw)
			if err != nil {
				return nil, fmt.Errorf("categoría %s: %w", letra, err)
			}
			*f.dst = v
		}
		t.Categories = append(t.Categories, cat)
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return t, nil
}

func cellText(s string) string {
	return strings.TrimSpace(reSpace.ReplaceAllString(html.UnescapeString(reTag.ReplaceAllString(s, " ")), " "))
}

// parseARS reads "$12.009.410,45".
func parseARS(s string) (float64, error) {
	t := strings.NewReplacer("$", "", ".", "", " ", "", " ", "").Replace(s)
	t = strings.Replace(t, ",", ".", 1)
	v, err := strconv.ParseFloat(t, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("importe inválido %q", s)
	}
	return v, nil
}

// Validate checks that the table is complete and consistent: categories A to
// K in order, increasing caps, and totals equal to tax + SIPA + health
// insurance.
func (t *Table) Validate() error {
	const letters = "ABCDEFGHIJK"
	if len(t.Categories) != len(letters) {
		return fmt.Errorf("se esperaban %d categorías y hay %d", len(letters), len(t.Categories))
	}
	if _, err := time.Parse("2006-01-02", t.ValidFrom); err != nil {
		return fmt.Errorf("vigencia inválida %q", t.ValidFrom)
	}
	for i, c := range t.Categories {
		if c.Letra != letters[i:i+1] {
			return fmt.Errorf("categoría %d: se esperaba %c y vino %q", i+1, letters[i], c.Letra)
		}
		if i > 0 && c.TopeAnual <= t.Categories[i-1].TopeAnual {
			return fmt.Errorf("el tope de %s no es mayor que el de %s", c.Letra, t.Categories[i-1].Letra)
		}
		if math.Abs(c.ImpServicios+c.SIPA+c.ObraSocial-c.TotalServicios) > 0.05 ||
			math.Abs(c.ImpBienes+c.SIPA+c.ObraSocial-c.TotalBienes) > 0.05 {
			return fmt.Errorf("categoría %s: los totales no coinciden con la suma de componentes", c.Letra)
		}
	}
	return nil
}

// FetchTable downloads and parses ARCA's public categories page. It sends no
// personal data: a plain GET of a public page.
func FetchTable(ctx context.Context, client *http.Client) (*Table, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, TableSource, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "monotributo-app (self-hosted)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ARCA respondió %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	t, err := ParseARCAPage(string(body))
	if err != nil {
		return nil, fmt.Errorf("la página de categorías de ARCA cambió de formato: %w", err)
	}
	now := time.Now()
	t.FetchedAt = &now
	return t, nil
}
