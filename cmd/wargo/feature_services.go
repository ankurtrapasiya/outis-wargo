// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"runtime"

	"github.com/kushalpandya/wargo/internal/server"
	"github.com/kushalpandya/wargo/internal/services"
)

func init() {
	server.RegisterFeature(func(*server.Deps) (server.Registrar, error) {
		switch runtime.GOOS {
		case "linux":
			return services.New(services.NewSystemd()), nil
		case "darwin":
			return services.New(services.NewLaunchd()), nil
		}
		return server.Unsupported("services"), nil
	})
}
