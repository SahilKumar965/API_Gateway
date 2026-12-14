//go:build !full

package gateway

import "errors"

func (g *Gateway) Full() (func(), error) { return nil, errors.New("build with -tags full") }
