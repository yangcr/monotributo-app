package app

import (
	"context"
	"encoding/json"
	"time"

	"monotributo/internal/monotributo"
)

// categoryTableKey caches the last valid category table read from ARCA.
const categoryTableKey = "categorias_tabla"

// TableStatus describes the category table in use.
type TableStatus struct {
	ValidFrom  string     `json:"validFrom"`
	Source     string     `json:"source"`
	FromARCA   bool       `json:"fromArca"` // false: the table built into the app
	FetchedAt  *time.Time `json:"fetchedAt,omitempty"`
	LastError  string     `json:"lastError,omitempty"`
	LastTry    *time.Time `json:"lastTry,omitempty"`
	AutoUpdate bool       `json:"autoUpdate"`
}

// LoadCategoryTable applies the table cached by a previous update, if it is
// valid and not older than the built-in one.
func (s *Service) LoadCategoryTable(ctx context.Context) {
	raw, err := s.Store.GetValue(ctx, categoryTableKey)
	if err != nil || raw == "" {
		return
	}
	var t monotributo.Table
	if json.Unmarshal([]byte(raw), &t) == nil && monotributo.SetCurrent(&t) {
		s.Log.Info("tabla de categorías cargada", "vigente_desde", t.ValidFrom)
	}
}

// RefreshCategoryTable reads the current table from ARCA's public page and
// applies it if it is valid and not older than the one in use.
func (s *Service) RefreshCategoryTable(ctx context.Context) (*TableStatus, error) {
	now := time.Now()
	s.tableMu.Lock()
	s.tableLastTry = &now
	s.tableMu.Unlock()
	t, err := monotributo.FetchTable(ctx, nil)
	if err != nil {
		s.tableMu.Lock()
		s.tableLastErr = err.Error()
		s.tableMu.Unlock()
		return s.CategoryTableStatus(), err
	}
	prev := monotributo.Current().ValidFrom
	if monotributo.SetCurrent(t) {
		b, _ := json.Marshal(t)
		if err := s.Store.SetValue(ctx, categoryTableKey, string(b)); err != nil {
			return nil, err
		}
		if t.ValidFrom != prev {
			s.Log.Info("tabla de categorías actualizada desde ARCA", "vigente_desde", t.ValidFrom, "antes", prev)
		}
	}
	s.tableMu.Lock()
	s.tableLastErr = ""
	s.tableMu.Unlock()
	return s.CategoryTableStatus(), nil
}

// CategoryTableStatus reports which table is in use and the last update try.
func (s *Service) CategoryTableStatus() *TableStatus {
	t := monotributo.Current()
	s.tableMu.Lock()
	defer s.tableMu.Unlock()
	return &TableStatus{
		ValidFrom: t.ValidFrom, Source: t.Source, FromARCA: t.FetchedAt != nil, FetchedAt: t.FetchedAt,
		LastError: s.tableLastErr, LastTry: s.tableLastTry, AutoUpdate: s.TableAutoUpdate,
	}
}

// KeepCategoryTableUpdated refreshes the table now and every day until ctx
// ends. Failures are logged and the table in use is kept.
func (s *Service) KeepCategoryTableUpdated(ctx context.Context) {
	for {
		rctx, cancel := context.WithTimeout(ctx, time.Minute)
		if _, err := s.RefreshCategoryTable(rctx); err != nil && ctx.Err() == nil {
			s.Log.Warn("no se pudo actualizar la tabla de categorías desde ARCA; sigo con la actual",
				"err", err, "vigente_desde", monotributo.Current().ValidFrom)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}
