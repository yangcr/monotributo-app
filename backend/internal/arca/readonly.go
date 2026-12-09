package arca

import (
	"context"
	"errors"
)

// ErrReadOnly is returned by a read-only client for any call that changes
// state in ARCA.
var ErrReadOnly = errors.New("modo sólo lectura (ARCA_READ_ONLY=true): no se emiten comprobantes ni se marcan comunicaciones como leídas")

// ReadOnly wraps a client so that it can only query ARCA: it refuses to
// request a CAE and to consume Ventanilla Electrónica messages (which marks
// them as read, with notification effects). Meant for validating production.
func ReadOnly(c Client) Client { return readOnly{c} }

type readOnly struct{ Client }

func (readOnly) FEAuthorize(context.Context, FERequest) (*AuthResult, error) { return nil, ErrReadOnly }
func (readOnly) FEXAuthorize(context.Context, FEXRequest) (*AuthResult, error) {
	return nil, ErrReadOnly
}
func (readOnly) VEConsume(context.Context, int64) (*VEMessage, error) { return nil, ErrReadOnly }
