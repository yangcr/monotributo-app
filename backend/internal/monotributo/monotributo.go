// Package monotributo holds the Régimen Simplificado category table and the
// due-date calendar.
package monotributo

import (
	"sync/atomic"
	"time"
)

// Category is one row of the official table.
type Category struct {
	Letra          string  `json:"letra"`
	TopeAnual      float64 `json:"topeAnual"`
	ImpServicios   float64 `json:"impuestoServicios"`
	ImpBienes      float64 `json:"impuestoBienes"`
	SIPA           float64 `json:"sipa"`
	ObraSocial     float64 `json:"obraSocial"`
	TotalServicios float64 `json:"totalServicios"`
	TotalBienes    float64 `json:"totalBienes"`
}

// Table is a full category table and where it came from.
type Table struct {
	ValidFrom  string     `json:"validFrom"` // YYYY-MM-DD
	Source     string     `json:"source"`
	FetchedAt  *time.Time `json:"fetchedAt,omitempty"` // nil: the table built into the app
	Categories []Category `json:"categories"`
}

// TableSource is ARCA's public page with the current table. ARCA has no web
// service for it; FetchTable reads this page.
const TableSource = "https://www.arca.gob.ar/monotributo/categorias.asp"

// Embedded is the table "Valores de aplicación desde el 1/08/2026", built
// into the app as a fallback. FetchTable keeps it up to date at runtime;
// update it here too each semester (February and August).
var Embedded = Table{
	ValidFrom: "2026-08-01",
	Source:    TableSource,
	Categories: []Category{
		{"A", 12009410.45, 5585.77, 5585.77, 18246.86, 25694.55, 49527.18, 49527.18},
		{"B", 17595182.74, 10612.98, 10612.98, 20071.55, 25694.55, 56379.08, 56379.08},
		{"C", 24670494.31, 18246.86, 16757.32, 22078.71, 25694.55, 66020.12, 64530.58},
		{"D", 30628651.43, 29790.79, 27742.67, 24286.58, 30535.56, 84612.93, 82564.81},
		{"E", 36028231.33, 55857.73, 44313.79, 26715.24, 37238.48, 119811.45, 108267.51},
		{"F", 45151659.41, 78573.20, 57719.64, 29386.76, 42824.25, 150784.21, 129930.65},
		{"G", 53995798.87, 142995.76, 71497.87, 41141.46, 46175.72, 230312.94, 158815.05},
		{"H", 81924660.37, 409623.31, 204811.64, 57598.04, 55485.33, 522706.68, 317895.01},
		{"I", 91699761.90, 814591.79, 325836.71, 80637.26, 68518.81, 963747.86, 474992.78},
		{"J", 105012519.20, 977510.14, 391004.07, 112892.16, 76897.46, 1167299.76, 580793.69},
		{"K", 126610838.75, 1368514.20, 456171.40, 158049.02, 87882.82, 1614446.04, 702103.24},
	},
}

var current atomic.Pointer[Table]

func init() { current.Store(&Embedded) }

// Current returns the table in use.
func Current() *Table { return current.Load() }

// SetCurrent replaces the table in use, if t is valid and not older than the
// current one. It reports whether it was applied.
func SetCurrent(t *Table) bool {
	if t == nil || t.Validate() != nil || t.ValidFrom < Current().ValidFrom {
		return false
	}
	current.Store(t)
	return true
}

// Lookup returns the category for a letter.
func Lookup(letra string) (Category, bool) {
	for _, c := range Current().Categories {
		if c.Letra == letra {
			return c, true
		}
	}
	return Category{}, false
}

// ForIncome returns the lowest category whose ceiling covers income, or
// false when the income exceeds category K.
func ForIncome(income float64) (Category, bool) {
	for _, c := range Current().Categories {
		if income <= c.TopeAnual {
			return c, true
		}
	}
	return Category{}, false
}

// Cuota returns the monthly payment for a category and activity.
func (c Category) Cuota(servicios bool) float64 {
	if servicios {
		return c.TotalServicios
	}
	return c.TotalBienes
}

// DueDate returns the due date of the monthly cuota for period (year, month):
// the 20th of that month, moved to the next business day when it falls on a
// weekend. National holidays are not considered.
func DueDate(year int, month time.Month, loc *time.Location) time.Time {
	d := time.Date(year, month, 20, 0, 0, 0, 0, loc)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

// Recategorizacion returns the next recategorization window start (the
// semestral recategorization happens in the first days of February and
// August, based on the last 12 months closed in January/July).
func Recategorizacion(now time.Time) time.Time {
	y := now.Year()
	cands := []time.Time{
		time.Date(y, time.February, 1, 0, 0, 0, 0, now.Location()),
		time.Date(y, time.August, 1, 0, 0, 0, 0, now.Location()),
		time.Date(y+1, time.February, 1, 0, 0, 0, 0, now.Location()),
	}
	for _, c := range cands {
		if !c.Before(now) {
			return c
		}
	}
	return cands[len(cands)-1]
}
