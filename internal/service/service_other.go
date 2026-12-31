//go:build !darwin && !windows

package service

import (
	"context"
	"errors"
)

func newManager(Options) (*manager, error) { return nil, errors.ErrUnsupported }

func status(context.Context) State { return Unknown }
