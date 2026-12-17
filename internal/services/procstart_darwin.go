// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"time"

	"github.com/kushalpandya/wargo/internal/libproc"
)

func procStart(pid int) (time.Time, error) {
	us, err := libproc.StartTime(pid)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMicro(int64(us)), nil
}
