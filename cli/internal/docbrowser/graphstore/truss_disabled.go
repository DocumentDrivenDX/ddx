//go:build !truss

package graphstore

import (
	"context"
	"errors"
)

const TrussEnabled = false

func OpenTruss(context.Context, string, string) (ManagedStore, error) {
	return nil, errors.New("this build does not include Truss")
}
