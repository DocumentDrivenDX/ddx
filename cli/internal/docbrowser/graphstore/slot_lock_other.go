//go:build !unix

package graphstore

import "context"

type slotLock struct{}

func acquireSlotLock(context.Context, string) (*slotLock, error) {
	return &slotLock{}, nil
}

func (*slotLock) Close() error { return nil }
