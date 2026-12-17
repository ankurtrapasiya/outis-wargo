// SPDX-License-Identifier: AGPL-3.0-only

//go:build !darwin

package services

import (
	"errors"
	"time"
)

func procStart(int) (time.Time, error) { return time.Time{}, errors.ErrUnsupported }
